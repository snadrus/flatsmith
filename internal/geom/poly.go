package geom

import (
	"math"
	"sort"
)

const (
	// BoundaryEps is the distance at which a point is treated as lying on a ring.
	BoundaryEps = 1e-4
	// CrossEps rejects intersections that only graze a vertex.
	CrossEps = 1e-9
)

// Dedup removes consecutive duplicates and a repeated closing vertex.
func Dedup(pts []Vec, eps float64) []Vec {
	if len(pts) == 0 {
		return nil
	}
	out := make([]Vec, 0, len(pts))
	for _, p := range pts {
		if len(out) == 0 || !out[len(out)-1].Nearly(p, eps) {
			out = append(out, p)
		}
	}
	if len(out) > 1 && out[0].Nearly(out[len(out)-1], eps) {
		out = out[:len(out)-1]
	}
	return out
}

// PointSegDist is the Euclidean distance from p to segment ab.
func PointSegDist(p, a, b Vec) float64 {
	ab := b.Sub(a)
	l2 := ab.Len2()
	if l2 < 1e-18 {
		return p.Dist(a)
	}
	t := Clamp(p.Sub(a).Dot(ab)/l2, 0, 1)
	return p.Dist(a.Add(ab.Mul(t)))
}

// OnBoundary reports whether p lies within eps of any edge of the ring.
func OnBoundary(poly []Vec, p Vec, eps float64) bool {
	n := len(poly)
	if n < 2 {
		return false
	}
	for i := 0; i < n; i++ {
		if PointSegDist(p, poly[i], poly[(i+1)%n]) <= eps {
			return true
		}
	}
	return false
}

// RayCast is an even-odd point-in-ring test. Boundary results are undefined;
// callers that need a strict interior test should reject boundary points first.
func RayCast(poly []Vec, p Vec) bool {
	n := len(poly)
	if n < 3 {
		return false
	}
	inside := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		yi, yj := poly[i].Y, poly[j].Y
		if (yi > p.Y) == (yj > p.Y) {
			continue
		}
		xi := poly[i].X
		xj := poly[j].X
		// Intersection of the edge with the horizontal ray to +∞.
		x := xi + (p.Y-yi)*(xj-xi)/(yj-yi)
		if x > p.X {
			inside = !inside
		}
	}
	return inside
}

// StrictInside is true when p is in the interior, not on the boundary.
func StrictInside(poly []Vec, p Vec) bool {
	if len(poly) < 3 {
		return false
	}
	if OnBoundary(poly, p, BoundaryEps) {
		return false
	}
	return RayCast(poly, p)
}

// ProperCross reports a transverse intersection of segments ab and cd
// that falls in the open interior of both segments.
func ProperCross(a, b, c, d Vec) bool {
	ab := b.Sub(a)
	cd := d.Sub(c)
	o1 := ab.Cross(c.Sub(a))
	o2 := ab.Cross(d.Sub(a))
	o3 := cd.Cross(a.Sub(c))
	o4 := cd.Cross(b.Sub(c))
	if o1*o2 < -CrossEps && o3*o4 < -CrossEps {
		return true
	}
	return false
}

// SegmentsTouch is true when the closed segments intersect or overlap, including endpoints.
func SegmentsTouch(a, b, c, d Vec) bool {
	if ProperCross(a, b, c, d) {
		return true
	}
	if PointSegDist(a, c, d) <= BoundaryEps || PointSegDist(b, c, d) <= BoundaryEps ||
		PointSegDist(c, a, b) <= BoundaryEps || PointSegDist(d, a, b) <= BoundaryEps {
		return true
	}
	// Collinear overlap: both endpoints project onto the other segment and the boxes overlap.
	if math.Abs(b.Sub(a).Cross(d.Sub(c))) > 1e-8*math.Max(1, b.Sub(a).Len()*d.Sub(c).Len()) {
		return false
	}
	return rangesOverlap(a.X, b.X, c.X, d.X) && rangesOverlap(a.Y, b.Y, c.Y, d.Y) &&
		PointSegDist(a, c, d) <= BoundaryEps*10
}

func rangesOverlap(a, b, c, d float64) bool {
	lo1, hi1 := math.Min(a, b), math.Max(a, b)
	lo2, hi2 := math.Min(c, d), math.Max(c, d)
	return hi1 >= lo2-BoundaryEps && hi2 >= lo1-BoundaryEps
}

// SegSegDist is the minimum distance between two closed segments.
func SegSegDist(a, b, c, d Vec) float64 {
	if SegmentsTouch(a, b, c, d) {
		return 0
	}
	return math.Min(
		math.Min(PointSegDist(a, c, d), PointSegDist(b, c, d)),
		math.Min(PointSegDist(c, a, b), PointSegDist(d, a, b)),
	)
}

// LineIntersect returns the intersection of infinite lines ab and cd.
func LineIntersect(a, b, c, d Vec) (Vec, bool) {
	ab := b.Sub(a)
	cd := d.Sub(c)
	den := ab.Cross(cd)
	if math.Abs(den) < 1e-12 {
		return Vec{}, false
	}
	t := c.Sub(a).Cross(cd) / den
	return a.Add(ab.Mul(t)), true
}

// RingDist is the minimum distance between two closed rings' boundaries.
func RingDist(a, b []Vec) float64 {
	if len(a) < 2 || len(b) < 2 {
		return math.Inf(1)
	}
	best := math.Inf(1)
	na, nb := len(a), len(b)
	for i := 0; i < na; i++ {
		a0, a1 := a[i], a[(i+1)%na]
		for j := 0; j < nb; j++ {
			d := SegSegDist(a0, a1, b[j], b[(j+1)%nb])
			if d < best {
				best = d
				if best <= BoundaryEps {
					return 0
				}
			}
		}
	}
	return best
}

// RingsCross is true when any edges properly cross.
func RingsCross(a, b []Vec) bool {
	na, nb := len(a), len(b)
	if na < 2 || nb < 2 {
		return false
	}
	for i := 0; i < na; i++ {
		a0, a1 := a[i], a[(i+1)%na]
		for j := 0; j < nb; j++ {
			if ProperCross(a0, a1, b[j], b[(j+1)%nb]) {
				return true
			}
		}
	}
	return false
}

// Body is one outer ring with holes cut out of it. Rings are implicitly closed.
// Outer is counter-clockwise and holes are clockwise when produced by the importer;
// collision tests do not require a particular winding.
type Body struct {
	Outer []Vec
	Holes [][]Vec
}

// Shape is the material of one rigid part. Islands inside holes are extra bodies.
type Shape struct {
	Bodies []Body
}

func (s Shape) Box() Box {
	b := EmptyBox()
	for _, body := range s.Bodies {
		for _, p := range body.Outer {
			b.Include(p)
		}
	}
	return b
}

func (s Shape) Area() float64 {
	var a float64
	for _, b := range s.Bodies {
		a += math.Abs(Shoelace(b.Outer))
		for _, h := range b.Holes {
			a -= math.Abs(Shoelace(h))
		}
	}
	if a < 0 {
		return 0
	}
	return a
}

// ContainsMaterial reports whether p is on solid material (not in a hole, not on a boundary).
func (s Shape) ContainsMaterial(p Vec) bool {
	for _, b := range s.Bodies {
		if !StrictInside(b.Outer, p) {
			continue
		}
		inHole := false
		for _, h := range b.Holes {
			if StrictInside(h, p) {
				inHole = true
				break
			}
		}
		if !inHole {
			return true
		}
	}
	return false
}

func (s Shape) rings() [][]Vec {
	var rings [][]Vec
	for _, b := range s.Bodies {
		rings = append(rings, b.Outer)
		rings = append(rings, b.Holes...)
	}
	return rings
}

func (s Shape) outers() [][]Vec {
	out := make([][]Vec, len(s.Bodies))
	for i, b := range s.Bodies {
		out[i] = b.Outer
	}
	return out
}

// MaterialOverlap reports whether the solid regions have positive-area intersection.
// Edge contact and shared vertices are not overlap.
func MaterialOverlap(a, b Shape) bool {
	if a.Box().Separated(b.Box(), 0) {
		return false
	}
	for _, body := range a.Bodies {
		for _, p := range body.Outer {
			if b.ContainsMaterial(p) {
				return true
			}
		}
	}
	for _, body := range b.Bodies {
		for _, p := range body.Outer {
			if a.ContainsMaterial(p) {
				return true
			}
		}
	}
	for _, ra := range a.rings() {
		for _, rb := range b.rings() {
			if RingsCross(ra, rb) {
				return true
			}
		}
	}
	// An edge can lie inside the other solid with both endpoints on the boundary
	// (parallel overlap of two rectangles). Sample along each outer edge.
	if ringSamplesInside(a, b) || ringSamplesInside(b, a) {
		return true
	}
	return false
}

func ringSamplesInside(from, host Shape) bool {
	for _, body := range from.Bodies {
		if edgeSamplesInside(body.Outer, host) {
			return true
		}
	}
	return false
}

func edgeSamplesInside(ring []Vec, host Shape) bool {
	n := len(ring)
	for i := 0; i < n; i++ {
		a := ring[i]
		b := ring[(i+1)%n]
		dist := a.Dist(b)
		steps := int(dist/2) + 1
		if steps < 4 {
			steps = 4
		}
		if steps > 24 {
			steps = 24
		}
		for k := 1; k < steps; k++ {
			p := a.Add(b.Sub(a).Mul(float64(k) / float64(steps)))
			if host.ContainsMaterial(p) {
				return true
			}
		}
	}
	return false
}

// holeContaining returns the hole ring of host that fully contains guest,
// meaning a vertex of guest is strictly inside that hole and guest is not in host material.
func holeContaining(host, guest Shape) ([]Vec, bool) {
	var probe *Vec
	for _, body := range guest.Bodies {
		if len(body.Outer) > 0 {
			p := body.Outer[0]
			probe = &p
			break
		}
	}
	if probe == nil {
		return nil, false
	}
	if host.ContainsMaterial(*probe) {
		return nil, false
	}
	for _, body := range host.Bodies {
		for _, h := range body.Holes {
			if StrictInside(h, *probe) {
				return h, true
			}
		}
	}
	return nil, false
}

// Clearance is the minimum distance between the solid boundaries of a and b.
// Overlapping material has clearance 0. A part sitting in a hole is measured
// against that hole ring (and any island), not against the distant outer wall.
func Clearance(a, b Shape) float64 {
	if MaterialOverlap(a, b) {
		return 0
	}
	if h, ok := holeContaining(b, a); ok {
		return clearanceInsideHole(a, b, h)
	}
	if h, ok := holeContaining(a, b); ok {
		return clearanceInsideHole(b, a, h)
	}
	return ringsMinDist(a.outers(), b.outers())
}

func clearanceInsideHole(inner, host Shape, hole []Vec) float64 {
	d := ringsMinDist(inner.outers(), [][]Vec{hole})
	for _, body := range host.Bodies {
		// Islands and the host outer both constrain the inner part if they are the nearest wall.
		// The hole ring is the void boundary; other outers cover islands.
		if len(body.Outer) == 0 {
			continue
		}
		// Skip the outer that owns this hole only when measuring the void gap —
		// distance to that outer is through material and is not the clearance.
		owns := false
		for _, h := range body.Holes {
			if ringID(h, hole) {
				owns = true
				break
			}
		}
		if owns {
			continue
		}
		d = math.Min(d, ringsMinDist(inner.outers(), [][]Vec{body.Outer}))
	}
	return d
}

func ringID(a, b []Vec) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return a[0] == b[0] && a[len(a)/2] == b[len(b)/2]
}

func ringsMinDist(as, bs [][]Vec) float64 {
	best := math.Inf(1)
	for _, a := range as {
		for _, b := range bs {
			d := RingDist(a, b)
			if d < best {
				best = d
			}
		}
	}
	return best
}

// TooClose is true when solids overlap or their clearance is below gap.
func TooClose(a, b Shape, gap float64) bool {
	if gap < 0 {
		gap = 0
	}
	if a.Box().Separated(b.Box(), gap) {
		// A part inside a hole can have a separated outer box relative to the
		// host box only when the host box is wrong. Outers' boxes contain holes,
		// so a part in a hole is inside the host box. Separation is conclusive.
		return false
	}
	if gap <= BoundaryEps {
		return MaterialOverlap(a, b)
	}
	return Clearance(a, b) < gap-1e-4
}

// TranslateShape returns a copy shifted by v.
func TranslateShape(s Shape, v Vec) Shape {
	out := Shape{Bodies: make([]Body, len(s.Bodies))}
	for i, b := range s.Bodies {
		out.Bodies[i].Outer = translateRing(b.Outer, v)
		out.Bodies[i].Holes = make([][]Vec, len(b.Holes))
		for j, h := range b.Holes {
			out.Bodies[i].Holes[j] = translateRing(h, v)
		}
	}
	return out
}

func translateRing(r []Vec, v Vec) []Vec {
	out := make([]Vec, len(r))
	for i, p := range r {
		out[i] = p.Add(v)
	}
	return out
}

// DouglasPeucker simplifies a closed or open polyline. Closed rings should not repeat the start point.
func DouglasPeucker(pts []Vec, tol float64) []Vec {
	if len(pts) < 3 || tol <= 0 {
		return append([]Vec(nil), pts...)
	}
	keep := make([]bool, len(pts))
	keep[0] = true
	keep[len(pts)-1] = true
	type span struct{ i, j int }
	stack := []span{{0, len(pts) - 1}}
	for len(stack) > 0 {
		sp := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		maxD := 0.0
		idx := -1
		a, b := pts[sp.i], pts[sp.j]
		for k := sp.i + 1; k < sp.j; k++ {
			d := PointSegDist(pts[k], a, b)
			if d > maxD {
				maxD = d
				idx = k
			}
		}
		if idx >= 0 && maxD > tol {
			keep[idx] = true
			stack = append(stack, span{sp.i, idx}, span{idx, sp.j})
		}
	}
	out := make([]Vec, 0, len(pts))
	for i, k := range keep {
		if k {
			out = append(out, pts[i])
		}
	}
	return out
}

// SimplifyClosed runs Douglas-Peucker on a ring and keeps it closed-implicit.
func SimplifyClosed(pts []Vec, tol float64) []Vec {
	if len(pts) < 4 {
		return append([]Vec(nil), pts...)
	}
	open := append(append([]Vec{}, pts...), pts[0])
	simp := DouglasPeucker(open, tol)
	return Dedup(simp, 1e-9)
}

// SortUniqueFloats sorts and unique-ifies with a tolerance, useful for tests.
func SortUniqueFloats(xs []float64, eps float64) []float64 {
	if len(xs) == 0 {
		return nil
	}
	sort.Float64s(xs)
	out := []float64{xs[0]}
	for _, x := range xs[1:] {
		if math.Abs(x-out[len(out)-1]) > eps {
			out = append(out, x)
		}
	}
	return out
}
