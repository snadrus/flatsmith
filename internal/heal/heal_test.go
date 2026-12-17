package heal

import (
	"math"
	"testing"

	"flatsmith/internal/geom"
)

func TestGapHealRectangle(t *testing.T) {
	open := []geom.Seg{
		geom.LineSeg(geom.Vec{0, 0}, geom.Vec{100, 0}),
		geom.LineSeg(geom.Vec{100, 0.02}, geom.Vec{100, 50}),
		geom.LineSeg(geom.Vec{99.98, 50}, geom.Vec{0, 50}),
		geom.LineSeg(geom.Vec{0, 49.99}, geom.Vec{0, 0.01}),
	}
	cs, warns := Build(nil, open, DefaultOptions())
	if len(cs) != 1 {
		t.Fatalf("contours %d warnings %v", len(cs), warns)
	}
	if math.Abs(cs[0].Area()-5000) > 5 {
		t.Fatalf("area %v", cs[0].Area())
	}
	if len(cs[0].Holes) != 0 {
		t.Fatal("unexpected hole")
	}
}

func TestCircleInsidePlateIsAHole(t *testing.T) {
	outer := []geom.Seg{
		geom.LineSeg(geom.Vec{0, 0}, geom.Vec{80, 0}),
		geom.LineSeg(geom.Vec{80, 0}, geom.Vec{80, 40}),
		geom.LineSeg(geom.Vec{80, 40}, geom.Vec{0, 40}),
		geom.LineSeg(geom.Vec{0, 40}, geom.Vec{0, 0}),
	}
	hole := []geom.Seg{geom.CircleSeg(geom.Vec{20, 20}, 5)}
	cs, _ := Build([][]geom.Seg{outer, hole}, nil, DefaultOptions())
	if len(cs) != 1 || len(cs[0].Holes) != 1 {
		t.Fatalf("contours %d", len(cs))
	}
	want := 80*40 - math.Pi*25
	if math.Abs(cs[0].Area()-want) > 1 {
		t.Fatalf("area %v want %v", cs[0].Area(), want)
	}
}
