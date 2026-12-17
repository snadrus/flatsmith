package geom

import (
	"math"
	"testing"
)

func rect(x, y, w, h float64) []Vec {
	return []Vec{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
}

func TestShoelaceAndInside(t *testing.T) {
	sq := rect(0, 0, 10, 10)
	if math.Abs(Shoelace(sq)-100) > 1e-6 {
		t.Fatalf("area %v", Shoelace(sq))
	}
	if !StrictInside(sq, Vec{5, 5}) {
		t.Fatal("center should be inside")
	}
	if StrictInside(sq, Vec{0, 5}) {
		t.Fatal("boundary is not strict interior")
	}
	if StrictInside(sq, Vec{-1, 5}) {
		t.Fatal("outside")
	}
	L := []Vec{{0, 0}, {60, 0}, {60, 20}, {20, 20}, {20, 60}, {0, 60}}
	if math.Abs(Shoelace(L)-2000) > 1e-6 {
		t.Fatalf("L area %v", Shoelace(L))
	}
	if !StrictInside(L, Vec{10, 40}) || StrictInside(L, Vec{40, 40}) {
		t.Fatal("L containment")
	}
}

func TestOverlapTouchAndHole(t *testing.T) {
	a := Shape{Bodies: []Body{{Outer: rect(0, 0, 10, 10)}}}
	touch := Shape{Bodies: []Body{{Outer: rect(10, 0, 10, 10)}}}
	if MaterialOverlap(a, touch) {
		t.Fatal("shared edge is contact, not overlap")
	}
	over := Shape{Bodies: []Body{{Outer: rect(9, 0, 10, 10)}}}
	if !MaterialOverlap(a, over) {
		t.Fatal("expected overlap")
	}
	inside := Shape{Bodies: []Body{{Outer: rect(2, 2, 2, 2)}}}
	if !MaterialOverlap(a, inside) {
		t.Fatal("contained part overlaps material")
	}
	if TooClose(a, touch, 0) {
		t.Fatal("zero gap allows contact")
	}
	if !TooClose(a, touch, 1) {
		t.Fatal("1mm gap should reject contact")
	}

	hole := circlePoly(Vec{50, 50}, 30, 48)
	frame := Shape{Bodies: []Body{{Outer: rect(0, 0, 100, 100), Holes: [][]Vec{hole}}}}
	slug := Shape{Bodies: []Body{{Outer: rect(45, 45, 10, 10)}}}
	if MaterialOverlap(frame, slug) {
		t.Fatal("square in the hole overlaps material")
	}
	gap := Clearance(frame, slug)
	if gap < 20 || gap > 26 {
		t.Fatalf("hole clearance = %v, want ~25", gap)
	}
	bridge := Shape{Bodies: []Body{{Outer: rect(10, 45, 25, 10)}}}
	if !MaterialOverlap(frame, bridge) {
		t.Fatal("bar crossing the hole wall should overlap")
	}
}

func circlePoly(c Vec, r float64, n int) []Vec {
	pts := make([]Vec, n)
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = Vec{c.X + r*math.Cos(a), c.Y + r*math.Sin(a)}
	}
	return pts
}

func TestBulgeArc(t *testing.T) {
	quarter := SegFromBulge(Vec{1, 0}, Vec{0, 1}, math.Tan(math.Pi/8))
	if quarter.Kind != Arc {
		t.Fatal("kind")
	}
	if math.Abs(quarter.Radius-1) > 1e-6 || quarter.Center.Dist(Vec{}) > 1e-6 {
		t.Fatalf("quarter center %v r %v", quarter.Center, quarter.Radius)
	}
	if quarter.Sweep < 0 || math.Abs(quarter.Sweep-math.Pi/2) > 1e-6 {
		t.Fatalf("sweep %v", quarter.Sweep)
	}
	semi := SegFromBulge(Vec{1, 0}, Vec{-1, 0}, 1)
	if math.Abs(semi.Radius-1) > 1e-6 || semi.Center.Dist(Vec{}) > 1e-5 {
		t.Fatalf("semi %+v", semi)
	}
	major := SegFromBulge(Vec{1, 0}, Vec{0, -1}, math.Tan(3*math.Pi/8))
	if math.Abs(major.Radius-1) > 1e-5 || major.Center.Dist(Vec{}) > 1e-4 {
		t.Fatalf("major center %v r %v sweep %v", major.Center, major.Radius, major.Sweep)
	}
	if math.Abs(major.Sweep-3*math.Pi/2) > 1e-4 {
		t.Fatalf("major sweep %v", major.Sweep)
	}
	pts := major.Tessellate(0.01)
	// The long way from (1,0) to (0,-1) passes through (-1,0).
	sawLeft := false
	for _, p := range pts {
		if p.X < -0.5 {
			sawLeft = true
		}
	}
	if !sawLeft {
		t.Fatal("major arc did not sweep the long way")
	}
}

func TestCircleAreaAndOffset(t *testing.T) {
	c := CircleSeg(Vec{0, 0}, 10)
	area := math.Abs(LoopArea([]Seg{c}))
	if math.Abs(area-math.Pi*100) > 1.5 {
		t.Fatalf("circle area %v", area)
	}
	sq := []Seg{
		LineSeg(Vec{0, 0}, Vec{100, 0}),
		LineSeg(Vec{100, 0}, Vec{100, 100}),
		LineSeg(Vec{100, 100}, Vec{0, 100}),
		LineSeg(Vec{0, 100}, Vec{0, 0}),
	}
	off, ok := OffsetLoop(sq, 2)
	if !ok {
		t.Fatal("offset")
	}
	bb := Bounds(TessellateLoop(off, 0.05))
	if math.Abs(bb.MinX+2) > 0.05 || math.Abs(bb.MinY+2) > 0.05 || math.Abs(bb.MaxX-102) > 0.05 || math.Abs(bb.MaxY-102) > 0.05 {
		t.Fatalf("offset bbox %+v", bb)
	}
	hole := CircleSeg(Vec{0, 0}, 10).Reverse()
	hoff, ok := OffsetLoop([]Seg{hole}, 1)
	if !ok || math.Abs(hoff[0].Radius-9) > 1e-6 {
		t.Fatalf("hole kerf %+v ok %v", hoff, ok)
	}
}

func TestSplineAndSimplify(t *testing.T) {
	ctrl := []Vec{{0, 0}, {0, 10}, {10, 10}, {10, 0}}
	knots := []float64{0, 0, 0, 0, 1, 1, 1, 1}
	pts, err := BSpline(3, knots, ctrl, nil, 9)
	if err != nil {
		t.Fatal(err)
	}
	mid := pts[len(pts)/2]
	if math.Abs(mid.X-5) > 0.2 || math.Abs(mid.Y-7.5) > 0.2 {
		t.Fatalf("spline mid %v", mid)
	}
	circ := circlePoly(Vec{0, 0}, 20, 80)
	simp := SimplifyClosed(circ, 0.3)
	if len(simp) >= len(circ) || len(simp) < 8 {
		t.Fatalf("simplify %d -> %d", len(circ), len(simp))
	}
}

func TestRasterTileAndMaxRect(t *testing.T) {
	g := NewGrid(20, 10, 1, 0, 0)
	RasterBodies(g, []Body{{Outer: rect(0, 0, 10, 10)}})
	// Cell centers 0.5..9.5 are inside [0,10].
	if !g.Get(0, 0) || !g.Get(9, 9) || !g.Get(5, 5) {
		t.Fatal("expected filled interior cells")
	}
	// The right-hand boundary may mark the next cell; well outside stays empty.
	if g.Get(14, 5) {
		t.Fatal("cell far outside the square was filled")
	}
	g.RebuildPrefix()
	if g.OccCount(0, 0, 10, 10) < 90 {
		t.Fatalf("occupied %d", g.OccCount(0, 0, 10, 10))
	}
	free := func(x, y int) bool { return !g.Get(x, y) }
	x, y, w, h := MaxFreeRect(g.W, g.H, free)
	if w*h < 50 {
		t.Fatalf("max free rect %d,%d %dx%d", x, y, w, h)
	}
}

func TestRangeAnyMask(t *testing.T) {
	g := NewGrid(80, 1, 1, 0, 0)
	g.Set(3, 0)
	g.Set(70, 0)
	if !g.RangeAny(0, 10, 0) || !g.RangeAny(60, 80, 0) {
		t.Fatal("expected bits")
	}
	if g.RangeAny(4, 70, 0) {
		t.Fatal("gap should be empty")
	}
}
