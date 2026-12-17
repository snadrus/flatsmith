package punch

import (
	"encoding/json"
	"math"
	"testing"

	"flatsmith/internal/geom"
)

func TestHitJSONKeepsPositionAndSize(t *testing.T) {
	plan := Assign([]Part{{Name: "p", Contours: []geom.Contour{{
		Outer: []geom.Seg{
			geom.LineSeg(geom.Vec{0, 0}, geom.Vec{20, 0}),
			geom.LineSeg(geom.Vec{20, 0}, geom.Vec{20, 10}),
			geom.LineSeg(geom.Vec{20, 10}, geom.Vec{0, 10}),
			geom.LineSeg(geom.Vec{0, 10}, geom.Vec{0, 0}),
		},
		Holes: [][]geom.Seg{{geom.CircleSeg(geom.Vec{8, 5}, 4)}},
	}}}}, nil)
	raw, err := json.Marshal(plan.Hits)
	if err != nil {
		t.Fatal(err)
	}
	var hits []map[string]any
	if err := json.Unmarshal(raw, &hits); err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	h := hits[0]
	for _, key := range []string{"x", "y", "w", "h"} {
		if _, ok := h[key].(float64); !ok {
			t.Fatalf("hit missing %s: %s", key, raw)
		}
	}
	if h["x"].(float64) == h["y"].(float64) && h["w"].(float64) == 0 {
		t.Fatalf("coordinates collapsed: %s", raw)
	}
}

func TestCircleRectObroundAndChanges(t *testing.T) {
	lib := DefaultLibrary()
	circ := []geom.Seg{geom.CircleSeg(geom.Vec{0, 0}, 5)}     // D10
	small := []geom.Seg{geom.CircleSeg(geom.Vec{30, 0}, 3.5)} // D7
	rect := []geom.Seg{
		geom.LineSeg(geom.Vec{0, 20}, geom.Vec{20, 20}),
		geom.LineSeg(geom.Vec{20, 20}, geom.Vec{20, 30}),
		geom.LineSeg(geom.Vec{20, 30}, geom.Vec{0, 30}),
		geom.LineSeg(geom.Vec{0, 30}, geom.Vec{0, 20}),
	}
	// 8×25 obround along X, radius 4, straight 17.
	r := 4.0
	slot := []geom.Seg{
		geom.LineSeg(geom.Vec{4, -4}, geom.Vec{21, -4}),
		geom.SegFromBulge(geom.Vec{21, -4}, geom.Vec{21, 4}, 1),
		geom.LineSeg(geom.Vec{21, 4}, geom.Vec{4, 4}),
		geom.SegFromBulge(geom.Vec{4, 4}, geom.Vec{4, -4}, 1),
	}
	_ = r
	outer := []geom.Seg{
		geom.LineSeg(geom.Vec{-30, -30}, geom.Vec{60, -30}),
		geom.LineSeg(geom.Vec{60, -30}, geom.Vec{60, 50}),
		geom.LineSeg(geom.Vec{60, 50}, geom.Vec{-30, 50}),
		geom.LineSeg(geom.Vec{-30, 50}, geom.Vec{-30, -30}),
	}
	part := Part{Name: "mix", Contours: []geom.Contour{{
		Outer: outer,
		Holes: [][]geom.Seg{circ, small, rect, slot},
	}}}
	plan := Assign([]Part{part}, lib)
	if plan.HitCount < 8 {
		t.Fatalf("hits %d", plan.HitCount)
	}
	if plan.ToolChanges < 3 {
		t.Fatalf("tool changes %d tools %v", plan.ToolChanges, plan.Tools)
	}
	var d10, d7, rectHits, slotHits int
	var d10tool, rectTool, slotTool string
	for _, h := range plan.Hits {
		switch {
		case math.Hypot(h.X, h.Y) < 2 && h.Shape == "round":
			d10++
			d10tool = h.Tool
		case math.Hypot(h.X-30, h.Y) < 6:
			d7++
		case h.Y > 18 && h.Y < 32 && h.X > -1 && h.X < 21 && h.Shape == "rect":
			rectHits++
			rectTool = h.Tool
		case h.Shape == "obround":
			slotHits++
			slotTool = h.Tool
		}
	}
	if d10 != 1 || d10tool != "R10" {
		t.Fatalf("10mm hole hits %d tool %s", d10, d10tool)
	}
	if d7 < 2 {
		t.Fatalf("7mm hole should nibble, hits near it %d", d7)
	}
	if rectHits != 1 || rectTool != "RE10x20" {
		t.Fatalf("rect hits %d tool %s", rectHits, rectTool)
	}
	if slotHits != 1 {
		t.Fatalf("slot hits %d tool %s", slotHits, slotTool)
	}
}
