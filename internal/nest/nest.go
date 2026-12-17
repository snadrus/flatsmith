// Package nest packs true-shape flat patterns onto rectangular sheets.
//
// Candidate positions come from a raster occupancy grid (fast rejection and
// bottom-left search, including concavities and holes). Each candidate is
// accepted or rejected with an exact polygon overlap and clearance test, then
// slid down and left until it meets the spacing limit. A part may sit in a
// hole of another part when the void is large enough.
package nest

import (
	"fmt"
	"math"
	"sort"

	"flatsmith/internal/geom"
)

// Part is one flat pattern and how many copies to nest.
type Part struct {
	ID        string
	Name      string
	Qty       int
	Lock      bool
	Contours  []geom.Contour
	Rotations []float64
}

// Request is a nesting job. Dimensions are millimetres.
type Request struct {
	SheetW, SheetH float64
	Margin         float64
	Spacing        float64
	Rotations      []float64
	Parts          []Part
	Resolution     float64
}

// Placement is one nested instance. World = Rotate(local, Rotation) + (X, Y).
type Placement struct {
	PartID   string
	Name     string
	Instance int
	Rotation float64
	X, Y     float64
	Area     float64
}

// Sheet is one plate after nesting.
type Sheet struct {
	Index         int
	Width, Height float64
	Placements    []Placement
	PartArea      float64
	Utilization   float64
	SkeletonArea  float64
	Remnant       []geom.Vec
	RemnantArea   float64
	FreeArea      float64
}

// Result is the full nest.
type Result struct {
	Sheets       []Sheet
	PartArea     float64
	SheetArea    float64
	Utilization  float64
	SkeletonArea float64
	RemnantArea  float64
	Resolution   float64
}

type orient struct {
	deg   float64
	shape geom.Shape
	box   geom.Box
	stamp *geom.Stamp
	area  float64
}

type instance struct {
	id, name string
	inst     int
	area     float64
	orients  []orient
}

type plate struct {
	grid   *geom.Grid
	placed []geom.Shape
	out    Sheet
}

// Pack nests every part instance. A part that does not fit on an empty sheet is an error.
func Pack(req Request) (Result, error) {
	if err := validate(&req); err != nil {
		return Result{}, err
	}
	insts, err := expand(req)
	if err != nil {
		return Result{}, err
	}
	var plates []*plate
	for _, inst := range insts {
		si, o, origin, ok := bestOnExisting(plates, inst, req)
		if ok {
			commit(plates[si], inst, o, origin, req)
			continue
		}
		pl, o, origin, err := openSheet(inst, req)
		if err != nil {
			return Result{}, err
		}
		commit(pl, inst, o, origin, req)
		plates = append(plates, pl)
	}
	res := Result{Resolution: req.Resolution}
	for i, pl := range plates {
		sh := pl.out
		sh.Index = i + 1
		sh.Width, sh.Height = req.SheetW, req.SheetH
		sh.Utilization = 0
		area := req.SheetW * req.SheetH
		if area > 0 {
			sh.Utilization = sh.PartArea / area
		}
		sh.SkeletonArea = area - sh.PartArea
		poly, polyArea, free := remnant(req, pl.placed)
		sh.Remnant = poly
		sh.RemnantArea = polyArea
		sh.FreeArea = free
		res.Sheets = append(res.Sheets, sh)
		res.PartArea += sh.PartArea
		res.SkeletonArea += sh.SkeletonArea
		res.RemnantArea += sh.RemnantArea
	}
	res.SheetArea = req.SheetW * req.SheetH * float64(len(res.Sheets))
	if res.SheetArea > 0 {
		res.Utilization = res.PartArea / res.SheetArea
	}
	return res, nil
}

func validate(req *Request) error {
	if req.SheetW <= 1 || req.SheetH <= 1 {
		return fmt.Errorf("nest: sheet %.1f×%.1f mm is too small", req.SheetW, req.SheetH)
	}
	if req.Margin < 0 || req.Spacing < 0 {
		return fmt.Errorf("nest: margin and spacing must be >= 0")
	}
	if req.Margin*2 >= req.SheetW || req.Margin*2 >= req.SheetH {
		return fmt.Errorf("nest: margin %.1f mm leaves no usable sheet", req.Margin)
	}
	if len(req.Rotations) == 0 {
		req.Rotations = []float64{0, 90, 180, 270}
	}
	req.Rotations = uniqueAngles(req.Rotations)
	if req.Resolution <= 0 {
		req.Resolution = autoRes(*req)
	}
	return nil
}

func expand(req Request) ([]instance, error) {
	var insts []instance
	for _, p := range req.Parts {
		if p.Qty < 0 {
			return nil, fmt.Errorf("nest: negative quantity for %s", p.Name)
		}
		if p.Qty > 400 {
			return nil, fmt.Errorf("nest: quantity %d for %s exceeds 400", p.Qty, p.Name)
		}
		if len(p.Contours) == 0 || p.Qty == 0 {
			if p.Qty > 0 && len(p.Contours) == 0 {
				return nil, fmt.Errorf("nest: part %s has no contours", p.Name)
			}
			continue
		}
		area := 0.0
		for _, c := range p.Contours {
			area += c.Area()
		}
		if area < 1e-3 {
			return nil, fmt.Errorf("nest: part %s has no area", p.Name)
		}
		angs := req.Rotations
		if p.Lock {
			angs = []float64{0}
		} else if len(p.Rotations) > 0 {
			angs = uniqueAngles(p.Rotations)
		}
		ors := buildOrients(p.Contours, angs, area, req.Resolution)
		if len(ors) == 0 {
			return nil, fmt.Errorf("nest: part %s produced no orientations", p.Name)
		}
		id := p.ID
		if id == "" {
			id = p.Name
		}
		name := p.Name
		if name == "" {
			name = id
		}
		for n := 0; n < p.Qty; n++ {
			insts = append(insts, instance{id: id, name: name, inst: n, area: area, orients: ors})
		}
	}
	if len(insts) == 0 {
		return nil, fmt.Errorf("nest: no parts")
	}
	if len(insts) > 500 {
		return nil, fmt.Errorf("nest: %d instances exceeds the 500 limit", len(insts))
	}
	sort.SliceStable(insts, func(i, j int) bool {
		if insts[i].area != insts[j].area {
			return insts[i].area > insts[j].area
		}
		if insts[i].name != insts[j].name {
			return insts[i].name < insts[j].name
		}
		return insts[i].inst < insts[j].inst
	})
	return insts, nil
}

func buildOrients(contours []geom.Contour, angles []float64, area, res float64) []orient {
	var out []orient
	seen := map[int]bool{}
	for _, deg := range angles {
		key := int(math.Round(normDeg(deg) * 100))
		if seen[key] {
			continue
		}
		seen[key] = true
		rotated := make([]geom.Contour, len(contours))
		for i, c := range contours {
			rotated[i] = geom.Contour{
				Outer: rotateSegs(c.Outer, deg),
				Holes: make([][]geom.Seg, len(c.Holes)),
			}
			for h, hole := range c.Holes {
				rotated[i].Holes[h] = rotateSegs(hole, deg)
			}
		}
		sh := shapeOf(rotated)
		if len(sh.Bodies) == 0 {
			continue
		}
		bb := sh.Box()
		out = append(out, orient{
			deg: normDeg(deg), shape: sh, box: bb, area: area,
			stamp: geom.StampFromBodies(sh.Bodies, res, bb),
		})
	}
	return out
}

func shapeOf(contours []geom.Contour) geom.Shape {
	sh := geom.Shape{}
	for _, c := range contours {
		b := c.BodyPoly(0.2)
		if len(b.Outer) > 96 {
			b.Outer = geom.SimplifyClosed(b.Outer, 0.3)
		}
		for i, h := range b.Holes {
			if len(h) > 64 {
				b.Holes[i] = geom.SimplifyClosed(h, 0.3)
			}
		}
		if len(b.Outer) >= 3 {
			sh.Bodies = append(sh.Bodies, b)
		}
	}
	return sh
}

func rotateSegs(segs []geom.Seg, deg float64) []geom.Seg {
	out := make([]geom.Seg, len(segs))
	for i, s := range segs {
		out[i] = s.Transform(deg, 0, 0)
	}
	return out
}

func bestOnExisting(plates []*plate, inst instance, req Request) (int, orient, geom.Vec, bool) {
	found := false
	var bestO orient
	var best geom.Vec
	bestSheet := -1
	bestY, bestX := math.Inf(1), math.Inf(1)
	for si, pl := range plates {
		for _, o := range inst.orients {
			origin, ok := locate(pl, o, req)
			if !ok {
				continue
			}
			minY := origin.Y + o.box.MinY
			minX := origin.X + o.box.MinX
			if !found || minY < bestY-1e-6 || (math.Abs(minY-bestY) <= 1e-6 && minX < bestX-1e-6) {
				found = true
				best = origin
				bestO = o
				bestSheet = si
				bestY, bestX = minY, minX
			}
		}
	}
	return bestSheet, bestO, best, found
}

func openSheet(inst instance, req Request) (*plate, orient, geom.Vec, error) {
	usableW := req.SheetW - 2*req.Margin
	usableH := req.SheetH - 2*req.Margin
	var best *orient
	for i := range inst.orients {
		o := &inst.orients[i]
		if o.box.Width() > usableW+1e-3 || o.box.Height() > usableH+1e-3 {
			continue
		}
		if best == nil || o.box.Height() < best.box.Height()-1e-6 ||
			(math.Abs(o.box.Height()-best.box.Height()) < 1e-6 && o.box.Width() < best.box.Width()) {
			best = o
		}
	}
	if best == nil {
		// Report the 0° box when present so the message matches the drawing.
		bb := inst.orients[0].box
		return nil, orient{}, geom.Vec{}, fmt.Errorf("nest: %s (%.1f×%.1f mm) does not fit on a %.1f×%.1f mm sheet with %.1f mm margin",
			inst.name, bb.Width(), bb.Height(), req.SheetW, req.SheetH, req.Margin)
	}
	gw := int(math.Floor(usableW / req.Resolution))
	gh := int(math.Floor(usableH / req.Resolution))
	if gw < 1 {
		gw = 1
	}
	if gh < 1 {
		gh = 1
	}
	pl := &plate{grid: geom.NewGrid(gw, gh, req.Resolution, req.Margin, req.Margin)}
	origin := geom.Vec{req.Margin - best.box.MinX, req.Margin - best.box.MinY}
	return pl, *best, origin, nil
}

func commit(pl *plate, inst instance, o orient, origin geom.Vec, req Request) {
	world := geom.TranslateShape(o.shape, origin)
	pl.placed = append(pl.placed, world)
	pl.out.Placements = append(pl.out.Placements, Placement{
		PartID: inst.id, Name: inst.name, Instance: inst.inst,
		Rotation: o.deg, X: origin.X, Y: origin.Y, Area: o.area,
	})
	pl.out.PartArea += o.area
	tmp := geom.NewGrid(pl.grid.W, pl.grid.H, pl.grid.Res, pl.grid.OriginX, pl.grid.OriginY)
	geom.RasterBodies(tmp, world.Bodies)
	if req.Spacing > 0 {
		r := int(math.Ceil(req.Spacing / req.Resolution))
		tmp.Dilate(r)
	}
	pl.grid.OrBits(tmp)
}

func locate(pl *plate, o orient, req Request) (geom.Vec, bool) {
	if pl.grid.W < 1 || pl.grid.H < 1 {
		return geom.Vec{}, false
	}
	pl.grid.RebuildPrefix()
	cands := candidates(pl.grid, o, req.Resolution)
	var best geom.Vec
	found := false
	bestY, bestX := math.Inf(1), math.Inf(1)
	for _, c := range cands {
		origin := cellOrigin(c[0], c[1], o, req)
		if !fits(origin, o, pl.placed, req) {
			nudged, ok := nudge(origin, o, pl.placed, req)
			if !ok || !fits(nudged, o, pl.placed, req) {
				continue
			}
			origin = nudged
		}
		origin = tighten(origin, o, pl.placed, req)
		if !fits(origin, o, pl.placed, req) {
			continue
		}
		minY := origin.Y + o.box.MinY
		minX := origin.X + o.box.MinX
		if !found || minY < bestY-1e-6 || (math.Abs(minY-bestY) <= 1e-6 && minX < bestX-1e-6) {
			found = true
			best = origin
			bestY, bestX = minY, minX
		}
	}
	return best, found
}

func cellOrigin(i, j int, o orient, req Request) geom.Vec {
	return geom.Vec{
		req.Margin + float64(i)*req.Resolution - o.box.MinX,
		req.Margin + float64(j)*req.Resolution - o.box.MinY,
	}
}

func candidates(g *geom.Grid, o orient, res float64) [][2]int {
	bw := int(math.Ceil((o.box.Width() / res) - 1e-9))
	bh := int(math.Ceil((o.box.Height() / res) - 1e-9))
	if bw < 1 {
		bw = 1
	}
	if bh < 1 {
		bh = 1
	}
	maxX := int(math.Floor((float64(g.W)*res-o.box.Width())/res + 1e-6))
	maxY := int(math.Floor((float64(g.H)*res-o.box.Height())/res + 1e-6))
	if maxX < 0 || maxY < 0 {
		return nil
	}
	var bbox *[2]int
	for y := 0; y <= maxY; y++ {
		for x := 0; x <= maxX; x++ {
			x1, y1 := x+bw, y+bh
			if x1 > g.W {
				x1 = g.W
			}
			if y1 > g.H {
				y1 = g.H
			}
			if g.OccCount(x, y, x1, y1) == 0 {
				bbox = &[2]int{x, y}
				break
			}
		}
		if bbox != nil {
			break
		}
	}
	step := 1
	if g.W*g.H > 80000 {
		step = min(bw, bh) / 8
		if step < 2 {
			step = 2
		}
		if step > 10 {
			step = 10
		}
	}
	limitY := maxY
	if bbox != nil {
		limitY = bbox[1]
	}
	var hits [][2]int
	rows := 0
	for y := 0; y <= limitY; y += step {
		xEnd := maxX
		if bbox != nil && y >= bbox[1] {
			xEnd = bbox[0] - 1
			if xEnd < 0 {
				break
			}
		}
		rowHit := false
		for x := 0; x <= xEnd; x += step {
			if o.stamp != nil && o.stamp.Fits(g, x, y) {
				fx, fy := refine(g, o.stamp, x, y, step, maxX, maxY)
				hits = append(hits, [2]int{fx, fy})
				rowHit = true
				if len(hits) >= 5 {
					break
				}
			}
		}
		if rowHit {
			rows++
			if rows >= 2 || len(hits) >= 5 {
				break
			}
		}
	}
	var out [][2]int
	if bbox != nil {
		out = append(out, *bbox)
	}
	out = append(out, hits...)
	return dedupCells(out)
}

func refine(g *geom.Grid, st *geom.Stamp, x, y, step, maxX, maxY int) (int, int) {
	if step <= 1 {
		return x, y
	}
	x0, y0 := x-step+1, y-step+1
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x > maxX {
		x = maxX
	}
	if y > maxY {
		y = maxY
	}
	for yy := y0; yy <= y; yy++ {
		for xx := x0; xx <= x; xx++ {
			if st.Fits(g, xx, yy) {
				return xx, yy
			}
		}
	}
	return x, y
}

func dedupCells(in [][2]int) [][2]int {
	seen := map[[2]int]bool{}
	var out [][2]int
	for _, c := range in {
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

func fits(origin geom.Vec, o orient, placed []geom.Shape, req Request) bool {
	bb := o.box.Translate(origin)
	if bb.MinX < req.Margin-1e-3 || bb.MinY < req.Margin-1e-3 {
		return false
	}
	if bb.MaxX > req.SheetW-req.Margin+1e-3 || bb.MaxY > req.SheetH-req.Margin+1e-3 {
		return false
	}
	world := geom.TranslateShape(o.shape, origin)
	for _, p := range placed {
		if geom.TooClose(world, p, req.Spacing) {
			return false
		}
	}
	return true
}

func nudge(origin geom.Vec, o orient, placed []geom.Shape, req Request) (geom.Vec, bool) {
	res := req.Resolution
	dirs := []geom.Vec{{1, 0}, {0, 1}, {1, 1}, {2, 0}, {0, 2}, {-1, 0}, {0, -1}}
	for _, d := range dirs {
		p := origin.Add(d.Mul(res))
		if fits(p, o, placed, req) {
			return p, true
		}
	}
	return origin, false
}

func tighten(origin geom.Vec, o orient, placed []geom.Shape, req Request) geom.Vec {
	limit := req.Spacing + 3*req.Resolution
	if limit < req.Resolution {
		limit = req.Resolution
	}
	step := math.Max(req.Resolution/2, 0.25)
	if step > 1 {
		step = 1
	}
	advance := func(dx, dy float64) {
		moved := 0.0
		for moved+step <= limit+1e-9 {
			nxt := geom.Vec{origin.X + dx*step, origin.Y + dy*step}
			if !fits(nxt, o, placed, req) {
				return
			}
			origin = nxt
			moved += step
		}
	}
	advance(0, -1)
	advance(-1, 0)
	return origin
}

func remnant(req Request, placed []geom.Shape) ([]geom.Vec, float64, float64) {
	res := req.Resolution
	if res < 1 && req.SheetW >= 400 {
		res = 1
	}
	gw := int(math.Floor(req.SheetW / res))
	gh := int(math.Floor(req.SheetH / res))
	if gw < 1 {
		gw = 1
	}
	if gh < 1 {
		gh = 1
	}
	g := geom.NewGrid(gw, gh, res, 0, 0)
	for _, s := range placed {
		for _, b := range s.Bodies {
			if len(b.Outer) >= 3 {
				geom.RasterBodies(g, []geom.Body{{Outer: b.Outer}})
			}
		}
	}
	free := func(x, y int) bool { return x >= 0 && y >= 0 && x < gw && y < gh && !g.Get(x, y) }
	rx, ry, rw, rh := geom.MaxFreeRect(gw, gh, free)
	rect := []geom.Vec{
		{float64(rx) * res, float64(ry) * res},
		{float64(rx+rw) * res, float64(ry) * res},
		{float64(rx+rw) * res, float64(ry+rh) * res},
		{float64(rx) * res, float64(ry+rh) * res},
	}
	rectArea := float64(rw*rh) * res * res
	freeCells := 0
	for y := 0; y < gh; y++ {
		for x := 0; x < gw; x++ {
			if free(x, y) {
				freeCells++
			}
		}
	}
	freeArea := float64(freeCells) * res * res
	loops := geom.TraceFree(g, free)
	if len(loops) > 0 && len(loops[0]) >= 4 {
		a := math.Abs(geom.Shoelace(loops[0]))
		if a > rectArea*0.8 && a < freeArea*1.25+res*res*4 {
			return simplifyPoly(loops[0], math.Max(res, 1)), a, freeArea
		}
	}
	return rect, rectArea, freeArea
}

func simplifyPoly(pts []geom.Vec, tol float64) []geom.Vec {
	if len(pts) < 8 {
		return pts
	}
	return geom.SimplifyClosed(pts, tol)
}

func autoRes(req Request) float64 {
	m := math.Max(req.SheetW, req.SheetH)
	res := 2.0
	switch {
	case m <= 150:
		res = 0.5
	case m <= 500:
		res = 1
	case m >= 2000:
		res = 2
	}
	if req.Spacing > 0 && res > req.Spacing {
		res = math.Max(0.5, req.Spacing)
	}
	return res
}

func normDeg(d float64) float64 {
	d = math.Mod(d, 360)
	if d < 0 {
		d += 360
	}
	return d
}

func uniqueAngles(in []float64) []float64 {
	seen := map[int]bool{}
	var out []float64
	for _, d := range in {
		k := int(math.Round(normDeg(d) * 1000))
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, normDeg(d))
	}
	if len(out) == 0 {
		return []float64{0}
	}
	return out
}

// Verify reports overlapping material or parts that leave the sheet.
func Verify(req Request, res Result) error {
	// Re-nest is not required: placements reference part geometry by id.
	byID := map[string]Part{}
	for _, p := range req.Parts {
		id := p.ID
		if id == "" {
			id = p.Name
		}
		byID[id] = p
	}
	for _, sh := range res.Sheets {
		shapes := make([]geom.Shape, len(sh.Placements))
		for i, pl := range sh.Placements {
			src, ok := byID[pl.PartID]
			if !ok {
				return fmt.Errorf("nest: verify missing part %s", pl.PartID)
			}
			var cs []geom.Contour
			for _, c := range src.Contours {
				cs = append(cs, transformContour(c, pl.Rotation, pl.X, pl.Y))
			}
			shapes[i] = shapeOf(cs)
			bb := shapes[i].Box()
			if bb.MinX < req.Margin-0.6 || bb.MinY < req.Margin-0.6 || bb.MaxX > req.SheetW-req.Margin+0.6 || bb.MaxY > req.SheetH-req.Margin+0.6 {
				return fmt.Errorf("nest: %s sits outside the sheet (box %.1f,%.1f–%.1f,%.1f)", pl.Name, bb.MinX, bb.MinY, bb.MaxX, bb.MaxY)
			}
		}
		for i := 0; i < len(shapes); i++ {
			for j := i + 1; j < len(shapes); j++ {
				if geom.MaterialOverlap(shapes[i], shapes[j]) {
					return fmt.Errorf("nest: %s overlaps %s on sheet %d", sh.Placements[i].Name, sh.Placements[j].Name, sh.Index)
				}
				if req.Spacing > 0.4 {
					gap := geom.Clearance(shapes[i], shapes[j])
					if gap < req.Spacing-0.75 {
						return fmt.Errorf("nest: %s and %s are %.2f mm apart, spacing is %.2f", sh.Placements[i].Name, sh.Placements[j].Name, gap, req.Spacing)
					}
				}
			}
		}
	}
	return nil
}

func transformContour(c geom.Contour, deg, x, y float64) geom.Contour {
	out := geom.Contour{Outer: make([]geom.Seg, len(c.Outer)), Holes: make([][]geom.Seg, len(c.Holes))}
	for i, s := range c.Outer {
		out.Outer[i] = s.Transform(deg, x, y)
	}
	for i, h := range c.Holes {
		out.Holes[i] = make([]geom.Seg, len(h))
		for j, s := range h {
			out.Holes[i][j] = s.Transform(deg, x, y)
		}
	}
	return out
}
