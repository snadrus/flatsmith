// Package geom is the 2D kernel for flatsmith: vectors, closed rings,
// arc segments, collision tests, and the occupancy grid used by nesting.
package geom

import "math"

// Vec is a point or vector in millimetres.
type Vec struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (v Vec) Add(o Vec) Vec     { return Vec{v.X + o.X, v.Y + o.Y} }
func (v Vec) Sub(o Vec) Vec     { return Vec{v.X - o.X, v.Y - o.Y} }
func (v Vec) Mul(s float64) Vec { return Vec{v.X * s, v.Y * s} }
func (v Vec) Dot(o Vec) float64 { return v.X*o.X + v.Y*o.Y }
func (v Vec) Cross(o Vec) float64 {
	return v.X*o.Y - v.Y*o.X
}
func (v Vec) Len() float64  { return math.Hypot(v.X, v.Y) }
func (v Vec) Len2() float64 { return v.X*v.X + v.Y*v.Y }
func (v Vec) Dist(o Vec) float64 {
	return math.Hypot(v.X-o.X, v.Y-o.Y)
}

// Rot rotates v around the origin by degrees, counter-clockwise.
func (v Vec) Rot(deg float64) Vec {
	if deg == 0 {
		return v
	}
	r := deg * math.Pi / 180
	s, c := math.Sincos(r)
	return Vec{v.X*c - v.Y*s, v.X*s + v.Y*c}
}

func (v Vec) Nearly(o Vec, eps float64) bool {
	return v.Dist(o) <= eps
}

// Unit returns the unit vector, or zero if v is tiny.
func (v Vec) Unit() Vec {
	l := v.Len()
	if l < 1e-15 {
		return Vec{}
	}
	return v.Mul(1 / l)
}

// Left returns the 90° counter-clockwise perpendicular.
func (v Vec) Left() Vec { return Vec{-v.Y, v.X} }

// Right returns the 90° clockwise perpendicular.
func (v Vec) Right() Vec { return Vec{v.Y, -v.X} }

// Box is an axis-aligned bounding box. An empty box has Min > Max.
type Box struct {
	MinX, MinY, MaxX, MaxY float64
}

func EmptyBox() Box {
	return Box{MinX: math.Inf(1), MinY: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1)}
}

func (b Box) Empty() bool { return b.MinX > b.MaxX || b.MinY > b.MaxY }

func (b Box) Width() float64  { return b.MaxX - b.MinX }
func (b Box) Height() float64 { return b.MaxY - b.MinY }
func (b Box) Area() float64 {
	if b.Empty() {
		return 0
	}
	return b.Width() * b.Height()
}

func (b Box) Center() Vec {
	return Vec{(b.MinX + b.MaxX) / 2, (b.MinY + b.MaxY) / 2}
}

func (b *Box) Include(p Vec) {
	if b.Empty() {
		b.MinX, b.MaxX = p.X, p.X
		b.MinY, b.MaxY = p.Y, p.Y
		return
	}
	b.MinX = math.Min(b.MinX, p.X)
	b.MinY = math.Min(b.MinY, p.Y)
	b.MaxX = math.Max(b.MaxX, p.X)
	b.MaxY = math.Max(b.MaxY, p.Y)
}

func (b Box) Translate(v Vec) Box {
	if b.Empty() {
		return b
	}
	return Box{b.MinX + v.X, b.MinY + v.Y, b.MaxX + v.X, b.MaxY + v.Y}
}

func (b Box) Expand(m float64) Box {
	if b.Empty() {
		return b
	}
	return Box{b.MinX - m, b.MinY - m, b.MaxX + m, b.MaxY + m}
}

// Contains reports whether p is inside, boundary included, with an absolute tolerance.
func (b Box) Contains(p Vec, eps float64) bool {
	return p.X >= b.MinX-eps && p.X <= b.MaxX+eps && p.Y >= b.MinY-eps && p.Y <= b.MaxY+eps
}

// Separated reports whether the boxes are more than gap apart (gap 0 means strict separation).
func (b Box) Separated(o Box, gap float64) bool {
	if b.Empty() || o.Empty() {
		return true
	}
	if b.MaxX+gap < o.MinX || o.MaxX+gap < b.MinX {
		return true
	}
	if b.MaxY+gap < o.MinY || o.MaxY+gap < b.MinY {
		return true
	}
	return false
}

func Bounds(pts []Vec) Box {
	b := EmptyBox()
	for _, p := range pts {
		b.Include(p)
	}
	return b
}

// Shoelace returns the signed area of an implicitly closed ring.
// Positive means counter-clockwise.
func Shoelace(pts []Vec) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	var s float64
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		s += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return s / 2
}

func AbsArea(pts []Vec) float64 { return math.Abs(Shoelace(pts)) }

// Clamp returns v limited to [lo, hi].
func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
