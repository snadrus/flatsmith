package geom

import "math"

// Kind discriminates straight cuts from circular arcs.
type Kind uint8

const (
	Line Kind = iota
	Arc
)

// Seg is a line or circular arc from A to B.
// Sweep is the signed central angle in radians, counter-clockwise positive.
// Radius is always non-negative. Full circles use Sweep = ±2π and A ≈ B.
type Seg struct {
	Kind   Kind
	A, B   Vec
	Center Vec
	Radius float64
	Sweep  float64
	CW     bool
}

func LineSeg(a, b Vec) Seg { return Seg{Kind: Line, A: a, B: b} }

func (s Seg) Length() float64 {
	if s.Kind == Arc {
		return math.Abs(s.Sweep) * s.Radius
	}
	return s.A.Dist(s.B)
}

func (s Seg) IsFullCircle() bool {
	return s.Kind == Arc && math.Abs(math.Abs(s.Sweep)-2*math.Pi) < 1e-3
}

// Reverse flips travel direction. Arc sweep and CW flip; the circle is unchanged.
func (s Seg) Reverse() Seg {
	s.A, s.B = s.B, s.A
	s.Sweep = -s.Sweep
	s.CW = !s.CW
	return s
}

// Transform rotates around the origin by deg, then translates.
func (s Seg) Transform(deg, tx, ty float64) Seg {
	o := Vec{tx, ty}
	s.A = s.A.Rot(deg).Add(o)
	s.B = s.B.Rot(deg).Add(o)
	if s.Kind == Arc {
		s.Center = s.Center.Rot(deg).Add(o)
	}
	return s
}

// Tessellate samples the segment. The start point is included; the end point is not,
// so a loop of segments concatenates without duplicates. tol is the max chord error in mm.
func (s Seg) Tessellate(tol float64) []Vec {
	if s.Kind == Line || s.Radius < 1e-9 || math.Abs(s.Sweep) < 1e-9 {
		return []Vec{s.A}
	}
	if tol <= 0 {
		tol = 0.2
	}
	r := s.Radius
	// cos(step/2) related chord error: tol = r (1 - cos(step/2)) roughly; use step from acos.
	ratio := Clamp(1-tol/r, -1, 1)
	step := 2 * math.Acos(ratio)
	if step < 1e-3 {
		step = 1e-3
	}
	n := int(math.Ceil(math.Abs(s.Sweep) / step))
	if n < 1 {
		n = 1
	}
	if n > 720 {
		n = 720
	}
	a0 := math.Atan2(s.A.Y-s.Center.Y, s.A.X-s.Center.X)
	pts := make([]Vec, 0, n)
	for i := 0; i < n; i++ {
		ang := a0 + s.Sweep*float64(i)/float64(n)
		pts = append(pts, Vec{s.Center.X + r*math.Cos(ang), s.Center.Y + r*math.Sin(ang)})
	}
	return pts
}

// TessellateLoop samples a closed loop. The ring is not explicitly closed.
func TessellateLoop(segs []Seg, tol float64) []Vec {
	var pts []Vec
	for _, s := range segs {
		pts = append(pts, s.Tessellate(tol)...)
	}
	return Dedup(pts, 1e-6)
}

// LoopArea is the signed area of a loop. Arc bulges are added analytically
// so a circle reports πr² rather than the area of its chord polygon.
func LoopArea(segs []Seg) float64 {
	if len(segs) == 0 {
		return 0
	}
	pts := make([]Vec, 0, len(segs))
	var bulge float64
	for _, s := range segs {
		pts = append(pts, s.A)
		if s.Kind == Arc && s.Radius > 0 && math.Abs(s.Sweep) > 1e-12 {
			bulge += 0.5 * s.Radius * s.Radius * (s.Sweep - math.Sin(s.Sweep))
		}
	}
	return Shoelace(pts) + bulge
}

// BoundsSegs is the bounding box of a loop.
func BoundsSegs(segs []Seg) Box {
	return Bounds(TessellateLoop(segs, 0.25))
}

// SegFromBulge converts an LWPOLYLINE bulge into a segment.
// bulge = tan(sweep/4); positive bulge is counter-clockwise.
func SegFromBulge(p1, p2 Vec, bulge float64) Seg {
	if math.Abs(bulge) < 1e-12 {
		return LineSeg(p1, p2)
	}
	dx := p2.X - p1.X
	dy := p2.Y - p1.Y
	chord := math.Hypot(dx, dy)
	if chord < 1e-12 {
		return LineSeg(p1, p2)
	}
	sweep := 4 * math.Atan(bulge)
	s2 := math.Sin(sweep / 2)
	if math.Abs(s2) < 1e-12 {
		return LineSeg(p1, p2)
	}
	rAbs := math.Abs(chord / (2 * s2))
	// Left normal of p1→p2. The center lies along this normal; major arcs flip it.
	nx := -dy / chord
	ny := dx / chord
	h := math.Sqrt(math.Max(0, rAbs*rAbs-(chord/2)*(chord/2)))
	if math.Abs(sweep) > math.Pi {
		h = -h
	}
	if sweep < 0 {
		h = -h
	}
	c := Vec{(p1.X+p2.X)/2 + nx*h, (p1.Y+p2.Y)/2 + ny*h}
	return Seg{
		Kind: Arc, A: p1, B: p2, Center: c, Radius: rAbs,
		Sweep: sweep, CW: sweep < 0,
	}
}

// ArcFromAngles builds the counter-clockwise DXF arc from startDeg to endDeg.
// Equal angles become a full circle.
func ArcFromAngles(c Vec, r, startDeg, endDeg float64) Seg {
	if r < 0 {
		r = -r
	}
	a0 := startDeg * math.Pi / 180
	a1 := endDeg * math.Pi / 180
	for a1 <= a0+1e-15 {
		a1 += 2 * math.Pi
	}
	sweep := a1 - a0
	if sweep > 2*math.Pi-1e-9 {
		sweep = 2 * math.Pi
	}
	A := Vec{c.X + r*math.Cos(a0), c.Y + r*math.Sin(a0)}
	end := a0 + sweep
	B := Vec{c.X + r*math.Cos(end), c.Y + r*math.Sin(end)}
	return Seg{Kind: Arc, A: A, B: B, Center: c, Radius: r, Sweep: sweep, CW: false}
}

// CircleSeg is a full counter-clockwise circle.
func CircleSeg(c Vec, r float64) Seg {
	if r < 0 {
		r = -r
	}
	a := Vec{c.X + r, c.Y}
	return Seg{Kind: Arc, A: a, B: a, Center: c, Radius: r, Sweep: 2 * math.Pi, CW: false}
}

// Subspan returns the portion of s from parameter t0 to t1, both in [0,1].
func (s Seg) Subspan(t0, t1 float64) Seg {
	if t0 < 0 {
		t0 = 0
	}
	if t1 > 1 {
		t1 = 1
	}
	if t1 < t0 {
		t0, t1 = t1, t0
	}
	if s.Kind == Line || s.Radius < 1e-12 {
		a := s.A.Add(s.B.Sub(s.A).Mul(t0))
		b := s.A.Add(s.B.Sub(s.A).Mul(t1))
		return LineSeg(a, b)
	}
	a0 := math.Atan2(s.A.Y-s.Center.Y, s.A.X-s.Center.X)
	ang0 := a0 + s.Sweep*t0
	ang1 := a0 + s.Sweep*t1
	r := s.Radius
	out := s
	out.A = Vec{s.Center.X + r*math.Cos(ang0), s.Center.Y + r*math.Sin(ang0)}
	out.B = Vec{s.Center.X + r*math.Cos(ang1), s.Center.Y + r*math.Sin(ang1)}
	out.Sweep = s.Sweep * (t1 - t0)
	out.CW = out.Sweep < 0
	return out
}

// PointAt returns the point at parameter t in [0,1].
func (s Seg) PointAt(t float64) Vec {
	t = Clamp(t, 0, 1)
	if s.Kind == Line || s.Radius < 1e-12 {
		return s.A.Add(s.B.Sub(s.A).Mul(t))
	}
	a0 := math.Atan2(s.A.Y-s.Center.Y, s.A.X-s.Center.X)
	ang := a0 + s.Sweep*t
	return Vec{s.Center.X + s.Radius*math.Cos(ang), s.Center.Y + s.Radius*math.Sin(ang)}
}

// WasteNormal returns the unit normal pointing to the right of travel
// (the waste side once outers are CCW and holes are CW).
func (s Seg) WasteNormal(t float64) Vec {
	if s.Kind == Line || s.Radius < 1e-12 {
		d := s.B.Sub(s.A)
		if d.Len() < 1e-12 {
			return Vec{0, -1}
		}
		return d.Right().Unit()
	}
	p := s.PointAt(t)
	radial := p.Sub(s.Center).Unit()
	// CCW travel has the center on the left, so right is +radial (outward).
	// CW travel has the center on the right, so right is -radial (inward).
	if s.Sweep >= 0 {
		return radial
	}
	return radial.Mul(-1)
}

// EnsureCCW reverses the loop when its signed area is negative.
func EnsureCCW(segs []Seg) []Seg {
	if LoopArea(segs) < 0 {
		return ReverseLoop(segs)
	}
	return segs
}

// EnsureCW reverses the loop when its signed area is positive.
func EnsureCW(segs []Seg) []Seg {
	if LoopArea(segs) > 0 {
		return ReverseLoop(segs)
	}
	return segs
}

// Contour is one solid outer loop with hole loops cut out of it.
type Contour struct {
	Outer []Seg
	Holes [][]Seg
}

// Area is the absolute material area in mm².
func (c Contour) Area() float64 {
	a := math.Abs(LoopArea(c.Outer))
	for _, h := range c.Holes {
		a -= math.Abs(LoopArea(h))
	}
	if a < 0 {
		return 0
	}
	return a
}

// BodyPoly tessellates the contour for collision and raster work.
func (c Contour) BodyPoly(tol float64) Body {
	b := Body{Outer: Dedup(TessellateLoop(c.Outer, tol), 1e-6)}
	for _, h := range c.Holes {
		b.Holes = append(b.Holes, Dedup(TessellateLoop(h, tol), 1e-6))
	}
	return b
}

func ReverseLoop(segs []Seg) []Seg {
	out := make([]Seg, len(segs))
	for i := range segs {
		out[i] = segs[len(segs)-1-i].Reverse()
	}
	return out
}

// BSpline samples a non-periodic NURBS. weights may be nil.
// The result is an open polyline including both ends.
func BSpline(degree int, knots []float64, ctrl []Vec, weights []float64, n int) ([]Vec, error) {
	if degree < 1 || len(ctrl) < degree+1 {
		return nil, errf("spline: degree %d with %d controls", degree, len(ctrl))
	}
	need := len(ctrl) + degree + 1
	if len(knots) < need {
		return nil, errf("spline: got %d knots, want %d", len(knots), need)
	}
	if n < 4 {
		n = 4
	}
	p := degree
	nCtrl := len(ctrl) - 1
	t0 := knots[p]
	t1 := knots[nCtrl+1]
	if t1 < t0 {
		t0, t1 = t1, t0
	}
	pts := make([]Vec, 0, n)
	for i := 0; i < n; i++ {
		t := t0
		if n > 1 {
			t = t0 + (t1-t0)*float64(i)/float64(n-1)
		}
		if i == n-1 {
			t = t1 - 1e-12*(1+math.Abs(t1))
		}
		pts = append(pts, deBoor(p, knots, ctrl, weights, t))
	}
	return pts, nil
}

func deBoor(p int, knots []float64, ctrl []Vec, weights []float64, t float64) Vec {
	n := len(ctrl) - 1
	if t <= knots[p] {
		return ctrl[0]
	}
	if t >= knots[n+1] {
		return ctrl[n]
	}
	k := p
	for k < n && !(t >= knots[k] && t < knots[k+1]) {
		k++
	}
	d := make([]Vec, p+1)
	w := make([]float64, p+1)
	for j := 0; j <= p; j++ {
		idx := k - p + j
		ww := 1.0
		if weights != nil && idx < len(weights) && weights[idx] != 0 {
			ww = weights[idx]
		}
		d[j] = ctrl[idx].Mul(ww)
		w[j] = ww
	}
	for r := 1; r <= p; r++ {
		for j := p; j >= r; j-- {
			i := k - p + j
			den := knots[i+p-r+1] - knots[i]
			alpha := 0.0
			if math.Abs(den) > 1e-15 {
				alpha = (t - knots[i]) / den
			}
			d[j] = d[j-1].Mul(1 - alpha).Add(d[j].Mul(alpha))
			w[j] = w[j-1]*(1-alpha) + w[j]*alpha
		}
	}
	if math.Abs(w[p]) < 1e-15 {
		return d[p]
	}
	return d[p].Mul(1 / w[p])
}

type splineError string

func (e splineError) Error() string { return string(e) }

func errf(format string, args ...any) error {
	return splineError(sprintf(format, args...))
}

func sprintf(format string, args ...any) string {
	return sprintfImpl(format, args...)
}
