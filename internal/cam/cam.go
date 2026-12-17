// Package cam builds laser and plasma toolpaths: holes before outers,
// lead-in and lead-out, micro-tabs, and common-line cuts on shared edges.
package cam

import (
	"math"
	"sort"

	"flatsmith/internal/geom"
)

// Config controls kerf compensation and the small motions around each contour.
type Config struct {
	Kerf       float64
	LeadIn     float64
	LeadOut    float64
	TabWidth   float64
	TabCount   int
	CommonLine bool
	SheetW     float64
	SheetH     float64
}

// Part is one placed instance in world millimetres.
type Part struct {
	ID       string
	Name     string
	Contours []geom.Contour
}

// Move is one rapid or feed segment. Arc moves carry the circle center.
// Each coordinate has its own tag: a tag on a grouped field applies only to the last name.
type Move struct {
	Kind   string  `json:"kind"`
	X1     float64 `json:"x1"`
	Y1     float64 `json:"y1"`
	X2     float64 `json:"x2"`
	Y2     float64 `json:"y2"`
	CX     float64 `json:"cx"`
	CY     float64 `json:"cy"`
	R      float64 `json:"r,omitempty"`
	Arc    bool    `json:"arc,omitempty"`
	CW     bool    `json:"cw,omitempty"`
	Pierce bool    `json:"pierce,omitempty"`
	Common bool    `json:"common,omitempty"`
	Part   string  `json:"part"`
	Seq    int     `json:"seq"`
}

// Program is the ordered sheet toolpath.
type Program struct {
	Moves            []Move
	CutLength        float64
	RapidLength      float64
	PierceCount      int
	CommonLineLength float64
	Warnings         []string
}

type mseg struct {
	seg  geom.Seg
	skip [][2]float64 // parameter intervals that are not cut
}

type contour struct {
	part   string
	hole   bool
	segs   []mseg
	poly   []geom.Vec
	anchor geom.Vec
}

// Plan builds a program for one sheet. Contours must already be in world coordinates.
func Plan(parts []Part, cfg Config) Program {
	if cfg.LeadIn <= 0 {
		cfg.LeadIn = 4
	}
	if cfg.LeadOut <= 0 {
		cfg.LeadOut = math.Min(2, cfg.LeadIn)
	}
	var prog Program
	var holes, outers []contour
	shapes := make([]geom.Shape, len(parts))
	for i, p := range parts {
		shapes[i] = partShape(p)
		for _, c := range p.Contours {
			outer := prepLoop(c.Outer, false, cfg, &prog)
			holesOf := make([][]mseg, len(c.Holes))
			var holePolys [][]geom.Vec
			for h, hole := range c.Holes {
				holesOf[h] = prepLoop(hole, true, cfg, &prog)
				holePolys = append(holePolys, ring(holesOf[h]))
			}
			outers = append(outers, contour{
				part: p.Name, hole: false, segs: outer, poly: ring(outer), anchor: anchorOf(outer),
			})
			for h := range holesOf {
				holes = append(holes, contour{
					part: p.Name, hole: true, segs: holesOf[h], poly: holePolys[h], anchor: anchorOf(holesOf[h]),
				})
			}
		}
	}
	if cfg.CommonLine {
		markCommon(outers, &prog)
	}
	cur := geom.Vec{}
	seq := 1
	for _, ct := range orderNN(holes, cur) {
		cur = emitContour(&prog, ct, cur, seq, cfg, shapes)
		seq++
	}
	for _, ct := range orderNN(outers, cur) {
		cur = emitContour(&prog, ct, cur, seq, cfg, shapes)
		seq++
	}
	for _, m := range prog.Moves {
		l := math.Hypot(m.X2-m.X1, m.Y2-m.Y1)
		if m.Arc && m.R > 0 {
			// length was stored approximately; recompute from sweep when possible
			l = arcLen(m)
		}
		switch m.Kind {
		case "rapid", "tab", "common":
			prog.RapidLength += l
		default:
			prog.CutLength += l
		}
		if m.Pierce {
			prog.PierceCount++
		}
	}
	return prog
}

func arcLen(m Move) float64 {
	if !m.Arc || m.R <= 0 {
		return math.Hypot(m.X2-m.X1, m.Y2-m.Y1)
	}
	a0 := math.Atan2(m.Y1-m.CY, m.X1-m.CX)
	a1 := math.Atan2(m.Y2-m.CY, m.X2-m.CX)
	d := a1 - a0
	if m.CW {
		if d > 0 {
			d -= 2 * math.Pi
		}
	} else if d < 0 {
		d += 2 * math.Pi
	}
	if math.Abs(d) < 1e-6 && math.Hypot(m.X2-m.X1, m.Y2-m.Y1) < 1e-4 {
		d = 2 * math.Pi
	}
	return math.Abs(d) * m.R
}

func partShape(p Part) geom.Shape {
	sh := geom.Shape{}
	for _, c := range p.Contours {
		b := c.BodyPoly(0.25)
		if len(b.Outer) >= 3 {
			sh.Bodies = append(sh.Bodies, b)
		}
	}
	return sh
}

func prepLoop(segs []geom.Seg, hole bool, cfg Config, prog *Program) []mseg {
	if hole {
		segs = geom.EnsureCW(segs)
	} else {
		segs = geom.EnsureCCW(segs)
	}
	if cfg.Kerf > 0.02 {
		if off, ok := geom.OffsetLoop(segs, cfg.Kerf/2); ok && len(off) > 0 {
			segs = off
		} else if prog != nil {
			prog.Warnings = append(prog.Warnings, "kerf offset skipped on a loop that collapsed")
		}
	}
	out := make([]mseg, 0, len(segs))
	for _, s := range segs {
		if s.Length() < 1e-5 {
			continue
		}
		out = append(out, mseg{seg: s})
	}
	return out
}

func ring(ms []mseg) []geom.Vec {
	var segs []geom.Seg
	for _, m := range ms {
		segs = append(segs, m.seg)
	}
	return geom.Dedup(geom.TessellateLoop(segs, 0.2), 1e-6)
}

func anchorOf(ms []mseg) geom.Vec {
	if len(ms) == 0 {
		return geom.Vec{}
	}
	return ms[0].seg.A
}

func orderNN(in []contour, start geom.Vec) []contour {
	left := append([]contour(nil), in...)
	var out []contour
	cur := start
	for len(left) > 0 {
		best := 0
		bestD := math.Inf(1)
		for i, c := range left {
			d := cur.Dist(c.anchor)
			if d < bestD {
				bestD = d
				best = i
			}
		}
		out = append(out, left[best])
		cur = left[best].anchor
		left = append(left[:best], left[best+1:]...)
	}
	return out
}

func markCommon(outers []contour, prog *Program) {
	const tol = 0.35
	const minLen = 8.0
	type hit struct {
		i, j   int
		si, sj int
		t0, t1 float64
		u0, u1 float64
		length float64
	}
	var hits []hit
	for i := 0; i < len(outers); i++ {
		for j := i + 1; j < len(outers); j++ {
			for si, a := range outers[i].segs {
				if a.seg.Kind != geom.Line {
					continue
				}
				for sj, b := range outers[j].segs {
					if b.seg.Kind != geom.Line {
						continue
					}
					t0, t1, u0, u1, length, ok := overlapLine(a.seg, b.seg, tol, minLen)
					if !ok {
						continue
					}
					hits = append(hits, hit{i, j, si, sj, t0, t1, u0, u1, length})
				}
			}
		}
	}
	// Shorter contours are cut second so the longer edge keeps the cut. Stable by index.
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].length > hits[b].length })
	used := map[[2]int]bool{}
	for _, h := range hits {
		ka := [2]int{h.i, h.si}
		kb := [2]int{h.j, h.sj}
		if used[ka] || used[kb] {
			continue
		}
		// The later contour in nearest-neighbor order skips the edge. With equal
		// anchors, the higher index skips — caller ordered holes/outers separately,
		// and index here is the pre-order slice. Skip the second index.
		outers[h.j].segs[h.sj].skip = append(outers[h.j].segs[h.sj].skip, [2]float64{h.u0, h.u1})
		used[ka] = true
		used[kb] = true
		prog.CommonLineLength += h.length
	}
}

func overlapLine(a, b geom.Seg, tol, minLen float64) (t0, t1, u0, u1, length float64, ok bool) {
	da := bVec(a)
	db := bVec(b)
	la, lb := da.Len(), db.Len()
	if la < 1 || lb < 1 {
		return
	}
	ua, ub := da.Mul(1/la), db.Mul(1/lb)
	if math.Abs(ua.Cross(ub)) > 0.05 {
		return
	}
	if distToLine(b.A, a.A, a.B) > tol || distToLine(b.B, a.A, a.B) > tol {
		return
	}
	proj := func(p, origin, dir geom.Vec) float64 { return p.Sub(origin).Dot(dir) }
	a0, a1 := 0.0, la
	pb0, pb1 := proj(b.A, a.A, ua), proj(b.B, a.A, ua)
	lo := math.Max(math.Min(a0, a1), math.Min(pb0, pb1))
	hi := math.Min(math.Max(a0, a1), math.Max(pb0, pb1))
	if hi-lo < minLen {
		return
	}
	t0, t1 = lo/la, hi/la
	// Map the overlap endpoints back onto b.
	pLo := a.A.Add(ua.Mul(lo))
	pHi := a.A.Add(ua.Mul(hi))
	qb0 := proj(pLo, b.A, ub) / lb
	qb1 := proj(pHi, b.A, ub) / lb
	u0, u1 = math.Min(qb0, qb1), math.Max(qb0, qb1)
	u0 = geom.Clamp(u0, 0, 1)
	u1 = geom.Clamp(u1, 0, 1)
	t0 = geom.Clamp(t0, 0, 1)
	t1 = geom.Clamp(t1, 0, 1)
	return t0, t1, u0, u1, hi - lo, u1-u0 > 0.05 && t1-t0 > 0.05
}

func bVec(s geom.Seg) geom.Vec { return s.B.Sub(s.A) }

func distToLine(p, a, b geom.Vec) float64 {
	ab := b.Sub(a)
	l := ab.Len()
	if l < 1e-9 {
		return p.Dist(a)
	}
	return math.Abs(ab.Cross(p.Sub(a))) / l
}

func emitContour(prog *Program, ct contour, cur geom.Vec, seq int, cfg Config, shapes []geom.Shape) geom.Vec {
	if len(ct.segs) == 0 {
		return cur
	}
	idx, t, pierce, attach, ok := chooseLead(ct, cfg, shapes)
	if !ok {
		idx, t = 0, 0
		attach = ct.segs[0].seg.A
		pierce = attach
		prog.Warnings = append(prog.Warnings, "lead-in fell back to the contour for "+ct.part)
	}
	path := rotateMarked(ct.segs, idx, t)
	if len(path) == 0 {
		return cur
	}
	attach = path[0].seg.A
	gaps := skipsToArc(path)
	if !ct.hole && cfg.TabCount > 0 && cfg.TabWidth > 0 {
		L := 0.0
		for _, m := range path {
			L += m.seg.Length()
		}
		gaps = append(gaps, tabGaps(L, cfg.TabCount, cfg.TabWidth)...)
	}
	gaps = mergeGaps(gaps)
	segs := make([]geom.Seg, len(path))
	for i, m := range path {
		segs[i] = m.seg
	}
	chains := slicePath(segs, gaps)
	// Rapid to the pierce, then lead-in.
	prog.Moves = append(prog.Moves, Move{
		Kind: "rapid", X1: cur.X, Y1: cur.Y, X2: pierce.X, Y2: pierce.Y, Part: ct.part, Seq: seq,
	})
	leadKind := "leadin"
	prog.Moves = append(prog.Moves, lineMove(leadKind, pierce, attach, ct.part, seq, true, false))
	end := attach
	for ci, chain := range chains {
		if ci > 0 {
			// Rapid across the gap from the previous end to this chain's start.
			start := chain[0].A
			kind := "tab"
			common := false
			if gapIsCommon(end, start, ct) {
				kind = "common"
				common = true
			}
			prog.Moves = append(prog.Moves, Move{
				Kind: kind, X1: end.X, Y1: end.Y, X2: start.X, Y2: start.Y,
				Part: ct.part, Seq: seq, Common: common,
			})
		}
		for _, s := range chain {
			prog.Moves = append(prog.Moves, segMove(s, ct.part, seq))
			end = s.B
		}
	}
	// Lead-out along the waste normal.
	n := path[0].seg.WasteNormal(0)
	// The path starts at the attach; waste normal of the first segment's start.
	outLen := cfg.LeadOut
	dest := end.Add(n.Mul(outLen))
	if end.Dist(attach) < 1.0 {
		dest = attach.Add(n.Mul(outLen))
		end = attach
	}
	prog.Moves = append(prog.Moves, lineMove("leadout", end, dest, ct.part, seq, false, false))
	return dest
}

func gapIsCommon(a, b geom.Vec, ct contour) bool {
	mid := a.Add(b).Mul(0.5)
	for _, m := range ct.segs {
		if len(m.skip) == 0 || m.seg.Kind != geom.Line {
			continue
		}
		if geom.PointSegDist(mid, m.seg.A, m.seg.B) < 0.4 {
			return true
		}
	}
	return false
}

func lineMove(kind string, a, b geom.Vec, part string, seq int, pierce, common bool) Move {
	return Move{
		Kind: kind, X1: a.X, Y1: a.Y, X2: b.X, Y2: b.Y,
		Part: part, Seq: seq, Pierce: pierce, Common: common,
	}
}

func segMove(s geom.Seg, part string, seq int) Move {
	m := Move{
		Kind: "cut", X1: s.A.X, Y1: s.A.Y, X2: s.B.X, Y2: s.B.Y,
		Part: part, Seq: seq,
	}
	if s.Kind == geom.Arc && s.Radius > 0 && math.Abs(s.Sweep) > 1e-4 {
		m.Arc = true
		m.CW = s.Sweep < 0
		m.CX, m.CY = s.Center.X, s.Center.Y
		m.R = s.Radius
	}
	return m
}

func chooseLead(ct contour, cfg Config, shapes []geom.Shape) (idx int, t float64, pierce, attach geom.Vec, ok bool) {
	type cand struct {
		i int
		l float64
	}
	var cs []cand
	for i, m := range ct.segs {
		cs = append(cs, cand{i, m.seg.Length()})
	}
	sort.Slice(cs, func(a, b int) bool { return cs[a].l > cs[b].l })
	lengths := []float64{cfg.LeadIn, cfg.LeadIn / 2, 1.5, 0.6}
	for _, c := range cs {
		m := ct.segs[c.i]
		if c.l < 0.4 {
			continue
		}
		for _, L := range lengths {
			if L <= 0.2 {
				continue
			}
			tt := 0.5
			at := m.seg.PointAt(tt)
			n := m.seg.WasteNormal(tt)
			pr := at.Add(n.Mul(L))
			if !leadOK(pr, at, ct, cfg, shapes) {
				continue
			}
			return c.i, tt, pr, at, true
		}
	}
	return 0, 0, geom.Vec{}, geom.Vec{}, false
}

func leadOK(pierce, attach geom.Vec, ct contour, cfg Config, shapes []geom.Shape) bool {
	if cfg.SheetW > 0 && cfg.SheetH > 0 {
		if pierce.X < -2 || pierce.Y < -2 || pierce.X > cfg.SheetW+2 || pierce.Y > cfg.SheetH+2 {
			return false
		}
	}
	if len(ct.poly) >= 3 {
		inside := geom.RayCast(ct.poly, pierce)
		if ct.hole && !inside {
			return false
		}
		if !ct.hole && inside {
			return false
		}
	}
	mid := pierce.Add(attach).Mul(0.5)
	for _, sh := range shapes {
		if sh.ContainsMaterial(pierce) || sh.ContainsMaterial(mid) {
			// A hole lead-in sits in the void, which is not material. An outer
			// lead-in must stay out of every solid, including this part.
			return false
		}
	}
	return true
}

func rotateMarked(ms []mseg, idx int, t float64) []mseg {
	if len(ms) == 0 {
		return nil
	}
	idx = idx % len(ms)
	if t < 0.02 {
		t = 0
	}
	if t > 0.98 {
		t = 0
		idx = (idx + 1) % len(ms)
	}
	var out []mseg
	if t > 0 && t < 1 {
		out = append(out, splitM(ms[idx], t, 1))
		for k := 1; k < len(ms); k++ {
			out = append(out, ms[(idx+k)%len(ms)])
		}
		out = append(out, splitM(ms[idx], 0, t))
	} else {
		for k := 0; k < len(ms); k++ {
			out = append(out, ms[(idx+k)%len(ms)])
		}
	}
	var clean []mseg
	for _, m := range out {
		if m.seg.Length() > 1e-4 {
			clean = append(clean, m)
		}
	}
	return clean
}

func splitM(m mseg, t0, t1 float64) mseg {
	if t1 < t0 {
		t0, t1 = t1, t0
	}
	seg := m.seg.Subspan(t0, t1)
	span := t1 - t0
	var skips [][2]float64
	if span > 1e-9 {
		for _, sk := range m.skip {
			lo := math.Max(sk[0], t0)
			hi := math.Min(sk[1], t1)
			if hi-lo < 1e-5 {
				continue
			}
			skips = append(skips, [2]float64{(lo - t0) / span, (hi - t0) / span})
		}
	}
	return mseg{seg: seg, skip: skips}
}

func skipsToArc(path []mseg) [][2]float64 {
	var gaps [][2]float64
	pos := 0.0
	for _, m := range path {
		L := m.seg.Length()
		for _, sk := range m.skip {
			gaps = append(gaps, [2]float64{pos + sk[0]*L, pos + sk[1]*L})
		}
		pos += L
	}
	return gaps
}

func tabGaps(length float64, count int, width float64) [][2]float64 {
	if length < 20 || width <= 0 || count <= 0 {
		return nil
	}
	maxN := int((length - 12) / (width + 12))
	if maxN < 1 {
		return nil
	}
	if count > maxN {
		count = maxN
	}
	var out [][2]float64
	for i := 0; i < count; i++ {
		c := length * (float64(i) + 1) / (float64(count) + 1)
		a, b := c-width/2, c+width/2
		if a < 5 || b > length-5 {
			continue
		}
		out = append(out, [2]float64{a, b})
	}
	return out
}

func mergeGaps(gaps [][2]float64) [][2]float64 {
	if len(gaps) == 0 {
		return nil
	}
	sort.Slice(gaps, func(i, j int) bool { return gaps[i][0] < gaps[j][0] })
	out := [][2]float64{gaps[0]}
	for _, g := range gaps[1:] {
		last := &out[len(out)-1]
		if g[0] <= last[1]+0.05 {
			if g[1] > last[1] {
				last[1] = g[1]
			}
			continue
		}
		out = append(out, g)
	}
	return out
}

func slicePath(segs []geom.Seg, gaps [][2]float64) [][]geom.Seg {
	var chains [][]geom.Seg
	var cur []geom.Seg
	flush := func() {
		if len(cur) > 0 {
			chains = append(chains, cur)
			cur = nil
		}
	}
	pos := 0.0
	for _, s := range segs {
		L := s.Length()
		if L < 1e-6 {
			continue
		}
		var cuts [][2]float64
		for _, g := range gaps {
			lo := math.Max(g[0], pos)
			hi := math.Min(g[1], pos+L)
			if hi-lo > 1e-4 {
				cuts = append(cuts, [2]float64{(lo - pos) / L, (hi - pos) / L})
			}
		}
		keeps := invertCuts(cuts)
		for _, k := range keeps {
			if k[1]-k[0] < 1e-4 {
				continue
			}
			if k[0] > 1e-3 {
				flush()
			}
			cur = append(cur, s.Subspan(k[0], k[1]))
			if k[1] < 1-1e-3 {
				flush()
			}
		}
		if len(keeps) == 0 {
			flush()
		}
		pos += L
	}
	flush()
	return chains
}

func invertCuts(cuts [][2]float64) [][2]float64 {
	if len(cuts) == 0 {
		return [][2]float64{{0, 1}}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i][0] < cuts[j][0] })
	var out [][2]float64
	cursor := 0.0
	for _, c := range cuts {
		if c[0] > cursor+1e-5 {
			out = append(out, [2]float64{cursor, c[0]})
		}
		if c[1] > cursor {
			cursor = c[1]
		}
	}
	if cursor < 1-1e-5 {
		out = append(out, [2]float64{cursor, 1})
	}
	return out
}
