package nest

import (
	"math"
	"testing"

	"flatsmith/internal/geom"
)

func rectPart(name string, w, h float64, qty int) Part {
	return Part{
		ID: name, Name: name, Qty: qty,
		Contours: []geom.Contour{{Outer: []geom.Seg{
			geom.LineSeg(geom.Vec{0, 0}, geom.Vec{w, 0}),
			geom.LineSeg(geom.Vec{w, 0}, geom.Vec{w, h}),
			geom.LineSeg(geom.Vec{w, h}, geom.Vec{0, h}),
			geom.LineSeg(geom.Vec{0, h}, geom.Vec{0, 0}),
		}}},
	}
}

func lPart(qty int) Part {
	pts := []geom.Vec{{0, 0}, {50, 0}, {50, 25}, {25, 25}, {25, 50}, {0, 50}}
	segs := make([]geom.Seg, len(pts))
	for i, p := range pts {
		segs[i] = geom.LineSeg(p, pts[(i+1)%len(pts)])
	}
	return Part{ID: "L", Name: "L", Qty: qty, Contours: []geom.Contour{{Outer: segs}}}
}

func TestRectangleTileNoOverlap(t *testing.T) {
	req := Request{
		SheetW: 100, SheetH: 100, Margin: 0, Spacing: 0,
		Parts: []Part{rectPart("sq", 50, 50, 4)},
	}
	res, err := Pack(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sheets) != 1 {
		t.Fatalf("sheets %d util %.3f", len(res.Sheets), res.Utilization)
	}
	if res.Utilization < 0.98 {
		t.Fatalf("util %.3f", res.Utilization)
	}
	if err := Verify(req, res); err != nil {
		t.Fatal(err)
	}
	if res.Sheets[0].RemnantArea > 5 {
		t.Fatalf("full sheet remnant %.2f", res.Sheets[0].RemnantArea)
	}
}

func TestTrueShapeBeatsBoundingBox(t *testing.T) {
	// Two 50×50 L's tile a 75×50 rectangle. Their bounding boxes need 100×50.
	req := Request{
		SheetW: 75, SheetH: 50, Margin: 0, Spacing: 0,
		Rotations: []float64{0, 90, 180, 270},
		Parts:     []Part{lPart(2)},
	}
	res, err := Pack(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sheets) != 1 {
		t.Fatalf("expected one sheet, got %d util %.3f", len(res.Sheets), res.Utilization)
	}
	if res.Utilization < 0.95 {
		t.Fatalf("util %.3f", res.Utilization)
	}
	if err := Verify(req, res); err != nil {
		t.Fatal(err)
	}
}

func TestMultiSheetAndRotationAndSpacing(t *testing.T) {
	req := Request{
		SheetW: 100, SheetH: 100, Margin: 0, Spacing: 0,
		Parts: []Part{rectPart("big", 60, 60, 3)},
	}
	res, err := Pack(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sheets) != 3 {
		t.Fatalf("sheets %d", len(res.Sheets))
	}
	if err := Verify(req, res); err != nil {
		t.Fatal(err)
	}
	if math.Abs(res.Utilization-0.36) > 0.02 {
		t.Fatalf("util %.3f", res.Utilization)
	}

	rot := Request{
		SheetW: 20, SheetH: 40, Margin: 0, Spacing: 0,
		Parts: []Part{rectPart("strip", 30, 10, 1)},
	}
	res, err = Pack(rot)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sheets) != 1 {
		t.Fatalf("rotation sheets %d", len(res.Sheets))
	}
	if math.Abs(res.Sheets[0].Placements[0].Rotation-90) > 0.1 && math.Abs(res.Sheets[0].Placements[0].Rotation-270) > 0.1 {
		t.Fatalf("rotation %v", res.Sheets[0].Placements[0].Rotation)
	}

	gap := Request{
		SheetW: 100, SheetH: 50, Margin: 0, Spacing: 5,
		Rotations: []float64{0},
		Parts:     []Part{rectPart("a", 40, 40, 2)},
	}
	res, err = Pack(gap)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sheets) != 1 || len(res.Sheets[0].Placements) != 2 {
		t.Fatalf("spacing pack sheets %d", len(res.Sheets))
	}
	if err := Verify(gap, res); err != nil {
		t.Fatal(err)
	}
}

func TestTooBig(t *testing.T) {
	_, err := Pack(Request{
		SheetW: 50, SheetH: 50, Margin: 5,
		Parts: []Part{rectPart("nope", 48, 10, 1)},
	})
	if err == nil {
		t.Fatal("expected fit error")
	}
}
