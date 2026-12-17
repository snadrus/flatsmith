package geom

import "math"

// Grid is a bit occupancy map. Cell (x, y) covers the world square
// [OriginX+x*Res, OriginX+(x+1)*Res) × [OriginY+y*Res, OriginY+(y+1)*Res).
type Grid struct {
	W, H             int
	Res              float64
	OriginX, OriginY float64
	words            int
	bits             []uint64
	pref             []int32
}

func NewGrid(w, h int, res, originX, originY float64) *Grid {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	words := (w + 63) / 64
	g := &Grid{
		W: w, H: h, Res: res,
		OriginX: originX, OriginY: originY,
		words: words,
		bits:  make([]uint64, h*words),
		pref:  make([]int32, (h+1)*(w+1)),
	}
	return g
}

func (g *Grid) Set(x, y int) {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return
	}
	g.bits[y*g.words+x/64] |= 1 << uint(x%64)
}

func (g *Grid) Get(x, y int) bool {
	if x < 0 || y < 0 || x >= g.W || y >= g.H {
		return false
	}
	return g.bits[y*g.words+x/64]&(1<<uint(x%64)) != 0
}

func (g *Grid) Clear() {
	for i := range g.bits {
		g.bits[i] = 0
	}
	for i := range g.pref {
		g.pref[i] = 0
	}
}

// RebuildPrefix recomputes the summed-area table of occupied cells.
func (g *Grid) RebuildPrefix() {
	stride := g.W + 1
	for i := range g.pref {
		g.pref[i] = 0
	}
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			occ := int32(0)
			if g.Get(x, y) {
				occ = 1
			}
			g.pref[(y+1)*stride+(x+1)] = g.pref[y*stride+(x+1)] + g.pref[(y+1)*stride+x] - g.pref[y*stride+x] + occ
		}
	}
}

// OccCount is the number of occupied cells in [x0,x1) × [y0,y1).
func (g *Grid) OccCount(x0, y0, x1, y1 int) int32 {
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > g.W {
		x1 = g.W
	}
	if y1 > g.H {
		y1 = g.H
	}
	if x0 >= x1 || y0 >= y1 {
		return 0
	}
	stride := g.W + 1
	return g.pref[y1*stride+x1] - g.pref[y0*stride+x1] - g.pref[y1*stride+x0] + g.pref[y0*stride+x0]
}

// RangeAny reports whether any cell in [x0, x1) on row y is occupied.
func (g *Grid) RangeAny(x0, x1, y int) bool {
	if y < 0 || y >= g.H {
		return true
	}
	if x0 < 0 {
		x0 = 0
	}
	if x1 > g.W {
		x1 = g.W
	}
	if x0 >= x1 {
		return false
	}
	row := g.bits[y*g.words:]
	for x := x0; x < x1; {
		word := x / 64
		end := (word + 1) * 64
		if end > x1 {
			end = x1
		}
		mask := ^uint64(0) << uint(x%64)
		if end%64 != 0 {
			mask &= (^uint64(0) >> uint(64-end%64))
		}
		if row[word]&mask != 0 {
			return true
		}
		x = end
	}
	return false
}

// OrBits unions other into g. Both grids must have the same dimensions.
func (g *Grid) OrBits(other *Grid) {
	n := len(g.bits)
	if len(other.bits) < n {
		n = len(other.bits)
	}
	for i := 0; i < n; i++ {
		g.bits[i] |= other.bits[i]
	}
}

// Dilate grows occupied cells by Chebyshev radius r (a conservative spacing buffer).
func (g *Grid) Dilate(r int) {
	if r <= 0 {
		return
	}
	src := append([]uint64(nil), g.bits...)
	words := g.words
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			if src[y*words+x/64]&(1<<uint(x%64)) == 0 {
				continue
			}
			y0 := y - r
			y1 := y + r
			x0 := x - r
			x1 := x + r
			if y0 < 0 {
				y0 = 0
			}
			if x0 < 0 {
				x0 = 0
			}
			if y1 >= g.H {
				y1 = g.H - 1
			}
			if x1 >= g.W {
				x1 = g.W - 1
			}
			for yy := y0; yy <= y1; yy++ {
				g.fillRange(x0, x1+1, yy)
			}
		}
	}
}

func (g *Grid) fillRange(x0, x1, y int) {
	if y < 0 || y >= g.H {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if x1 > g.W {
		x1 = g.W
	}
	row := g.bits[y*g.words:]
	for x := x0; x < x1; {
		word := x / 64
		end := (word + 1) * 64
		if end > x1 {
			end = x1
		}
		mask := ^uint64(0) << uint(x%64)
		if end%64 != 0 {
			mask &= (^uint64(0) >> uint(64-end%64))
		}
		row[word] |= mask
		x = end
	}
}

// Stamp is the solid cells of a part in local grid coordinates.
// (0,0) corresponds to the part bounding-box minimum.
type Stamp struct {
	W, H  int
	Rows  [][][2]int // per local row, inclusive-exclusive x spans
	Solid int
}

// Fits reports whether every solid cell of the stamp is free on g at offset (ox, oy).
// Empty padding past the grid is ignored; a solid cell outside the grid does not fit.
func (s *Stamp) Fits(g *Grid, ox, oy int) bool {
	if s == nil || ox < 0 || oy < 0 {
		return false
	}
	for sy, spans := range s.Rows {
		gy := oy + sy
		if len(spans) == 0 {
			continue
		}
		if gy < 0 || gy >= g.H {
			return false
		}
		for _, sp := range spans {
			x0 := ox + sp[0]
			x1 := ox + sp[1]
			if x0 < 0 || x1 > g.W {
				return false
			}
			if g.RangeAny(x0, x1, gy) {
				return false
			}
		}
	}
	return true
}

// RasterRings fills solid material: cell centers strictly inside an outer ring
// and not strictly inside any of that body's holes. Boundary cells the edges
// pass through are also set so the stamp is slightly conservative.
func RasterBodies(g *Grid, bodies []Body) {
	// Islands (a body whose outer sits inside another body's hole) are filled
	// after hole subtraction so the parent hole does not erase them.
	isIsland := make([]bool, len(bodies))
	for i, b := range bodies {
		if len(b.Outer) == 0 {
			continue
		}
		p := b.Outer[0]
		for j, o := range bodies {
			if i == j {
				continue
			}
			for _, h := range o.Holes {
				if RayCast(h, p) {
					isIsland[i] = true
				}
			}
		}
	}
	draw := func(b Body) {
		rasterRing(g, b.Outer, true)
		for _, h := range b.Holes {
			rasterRing(g, h, false)
		}
	}
	for i, b := range bodies {
		if !isIsland[i] {
			draw(b)
		}
	}
	for i, b := range bodies {
		if isIsland[i] {
			draw(b)
		}
	}
}

func rasterRing(g *Grid, poly []Vec, set bool) {
	if len(poly) < 3 {
		return
	}
	bb := Bounds(poly)
	y0 := int(math.Floor((bb.MinY - g.OriginY) / g.Res))
	y1 := int(math.Ceil((bb.MaxY - g.OriginY) / g.Res))
	if y0 < 0 {
		y0 = 0
	}
	if y1 > g.H {
		y1 = g.H
	}
	n := len(poly)
	for y := y0; y < y1; y++ {
		wy := g.OriginY + (float64(y)+0.5)*g.Res
		xs := make([]float64, 0, 8)
		for i := 0; i < n; i++ {
			a := poly[i]
			b := poly[(i+1)%n]
			if a.Y == b.Y {
				continue
			}
			lo, hi := a, b
			if lo.Y > hi.Y {
				lo, hi = hi, lo
			}
			if wy < lo.Y || wy >= hi.Y {
				continue
			}
			t := (wy - lo.Y) / (hi.Y - lo.Y)
			xs = append(xs, lo.X+t*(hi.X-lo.X))
		}
		if len(xs) < 2 {
			continue
		}
		sortFloat(xs)
		for i := 0; i+1 < len(xs); i += 2 {
			xa := int(math.Floor((xs[i] - g.OriginX) / g.Res))
			xb := int(math.Ceil((xs[i+1] - g.OriginX) / g.Res))
			// Cell centers strictly between the intersections.
			for x := xa; x < xb; x++ {
				cx := g.OriginX + (float64(x)+0.5)*g.Res
				if cx <= xs[i] || cx >= xs[i+1] {
					continue
				}
				if set {
					g.Set(x, y)
				} else if x >= 0 && y >= 0 && x < g.W && y < g.H {
					g.bits[y*g.words+x/64] &^= 1 << uint(x%64)
				}
			}
		}
	}
}

func markEdges(g *Grid, poly []Vec) {
	n := len(poly)
	if n < 2 {
		return
	}
	for i := 0; i < n; i++ {
		a := poly[i]
		b := poly[(i+1)%n]
		markSegment(g, a, b)
	}
}

func markSegment(g *Grid, a, b Vec) {
	ax := (a.X - g.OriginX) / g.Res
	ay := (a.Y - g.OriginY) / g.Res
	bx := (b.X - g.OriginX) / g.Res
	by := (b.Y - g.OriginY) / g.Res
	steps := int(math.Hypot(bx-ax, by-ay)*2) + 1
	if steps > 10000 {
		steps = 10000
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := int(math.Floor(ax + (bx-ax)*t))
		y := int(math.Floor(ay + (by-ay)*t))
		g.Set(x, y)
	}
}

func sortFloat(xs []float64) {
	// Small insertion sort; scanline intersection counts are tiny.
	for i := 1; i < len(xs); i++ {
		v := xs[i]
		j := i
		for j > 0 && xs[j-1] > v {
			xs[j] = xs[j-1]
			j--
		}
		xs[j] = v
	}
}

// StampFromBodies rasterizes bodies into a stamp whose origin is bb.Min.
func StampFromBodies(bodies []Body, res float64, bb Box) *Stamp {
	w := int(math.Ceil(bb.Width()/res)) + 1
	h := int(math.Ceil(bb.Height()/res)) + 1
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	// Pad by one cell so boundary marks fit.
	g := NewGrid(w+1, h+1, res, bb.MinX, bb.MinY)
	RasterBodies(g, bodies)
	st := &Stamp{W: g.W, H: g.H, Rows: make([][][2]int, g.H)}
	for y := 0; y < g.H; y++ {
		x := 0
		for x < g.W {
			if !g.Get(x, y) {
				x++
				continue
			}
			x0 := x
			for x < g.W && g.Get(x, y) {
				x++
			}
			st.Rows[y] = append(st.Rows[y], [2]int{x0, x})
			st.Solid += x - x0
		}
	}
	return st
}

// MaxFreeRect finds the largest axis-aligned free rectangle.
// free(x,y) == true means the cell is usable remnant.
func MaxFreeRect(w, h int, free func(x, y int) bool) (x, y, rw, rh int) {
	if w <= 0 || h <= 0 {
		return
	}
	height := make([]int, w)
	best := 0
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			if free(col, row) {
				height[col]++
			} else {
				height[col] = 0
			}
		}
		stack := []int{-1}
		for col := 0; col <= w; col++ {
			hh := 0
			if col < w {
				hh = height[col]
			}
			for len(stack) > 1 && height[stack[len(stack)-1]] > hh {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				ph := height[top]
				left := stack[len(stack)-1]
				pw := col - left - 1
				if ph*pw > best {
					best = ph * pw
					x = left + 1
					y = row - ph + 1
					rw = pw
					rh = ph
				}
			}
			stack = append(stack, col)
		}
	}
	return
}

// gridPt is a cell-corner coordinate on a raster.
type gridPt struct{ x, y int }

// TraceFree extracts the boundary loops of free cells as closed rings in world
// coordinates (cell-corner space). The largest-area loop is returned first.
func TraceFree(g *Grid, free func(x, y int) bool) [][]Vec {
	adj := map[gridPt][]gridPt{}
	add := func(a, b gridPt) {
		adj[a] = append(adj[a], b)
	}
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			if !free(x, y) {
				continue
			}
			// bottom y, top y+1, left x, right x+1
			if y == 0 || !free(x, y-1) {
				add(gridPt{x, y}, gridPt{x + 1, y}) // bottom, free above = left if walking +x? walking +x, left is +y. Yes free is +y.
			}
			if x == g.W-1 || !free(x+1, y) {
				add(gridPt{x + 1, y}, gridPt{x + 1, y + 1})
			}
			if y == g.H-1 || !free(x, y+1) {
				add(gridPt{x + 1, y + 1}, gridPt{x, y + 1})
			}
			if x == 0 || !free(x-1, y) {
				add(gridPt{x, y + 1}, gridPt{x, y})
			}
		}
	}
	used := map[[2]gridPt]bool{}
	var loops [][]Vec
	for a, bs := range adj {
		for _, b := range bs {
			key := [2]gridPt{a, b}
			if used[key] {
				continue
			}
			var ring []Vec
			cur, next := a, b
			guard := 0
			for guard < g.W*g.H*8+10 {
				guard++
				used[[2]gridPt{cur, next}] = true
				ring = append(ring, Vec{
					g.OriginX + float64(cur.x)*g.Res,
					g.OriginY + float64(cur.y)*g.Res,
				})
				cands := adj[next]
				if len(cands) == 0 {
					break
				}
				// Prefer the straightest left turn to stay on the boundary.
				prev := cur
				cur = next
				next = chooseTurn(prev, cur, cands, used)
				if next == (gridPt{}) && len(cands) > 0 {
					next = cands[0]
				}
				if cur == a && next == b {
					break
				}
				if used[[2]gridPt{cur, next}] {
					break
				}
			}
			if len(ring) >= 4 {
				loops = append(loops, Dedup(ring, g.Res*0.1))
			}
		}
	}
	// Largest absolute area first.
	bestI := 0
	bestA := -1.0
	for i, lp := range loops {
		a := math.Abs(Shoelace(lp))
		if a > bestA {
			bestA = a
			bestI = i
		}
	}
	if len(loops) > 1 && bestI != 0 {
		loops[0], loops[bestI] = loops[bestI], loops[0]
	}
	return loops
}

func chooseTurn(prev, cur gridPt, cands []gridPt, used map[[2]gridPt]bool) gridPt {
	in := gridPt{cur.x - prev.x, cur.y - prev.y}
	best := gridPt{}
	bestScore := math.Inf(-1)
	found := false
	for _, c := range cands {
		if used[[2]gridPt{cur, c}] {
			continue
		}
		out := gridPt{c.x - cur.x, c.y - cur.y}
		// Cross > 0 is a left turn. Score prefers left, then straight.
		cross := in.x*out.y - in.y*out.x
		dot := in.x*out.x + in.y*out.y
		score := float64(cross)*2 + float64(dot)
		if !found || score > bestScore {
			bestScore = score
			best = c
			found = true
		}
	}
	return best
}
