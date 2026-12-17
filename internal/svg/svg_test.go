package svg

import (
	"math"
	"testing"

	"flatsmith/internal/geom"
)

func TestQuarterArcCenter(t *testing.T) {
	subs, _, err := ParseBytes([]byte(`<svg><path d="M1 0 A1 1 0 0 1 0 1"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 || len(subs[0].Segs) != 1 || subs[0].Segs[0].Kind != geom.Arc {
		t.Fatalf("%+v", subs)
	}
	s := subs[0].Segs[0]
	if s.Center.Dist(geom.Vec{}) > 1e-4 || math.Abs(s.Radius-1) > 1e-4 {
		t.Fatalf("arc center %v r %v sweep %v", s.Center, s.Radius, s.Sweep)
	}
	if math.Abs(s.Sweep-math.Pi/2) > 1e-3 {
		t.Fatalf("sweep %v", s.Sweep)
	}
}

func TestTransformOrder(t *testing.T) {
	// scale first, then translate: (1,0) → (2,0) → (12,0)
	m := parseTransform("translate(10 0) scale(2)")
	p := m.apply(geom.Vec{1, 0})
	if math.Abs(p.X-12) > 1e-9 || math.Abs(p.Y) > 1e-9 {
		t.Fatalf("point %v", p)
	}
}
