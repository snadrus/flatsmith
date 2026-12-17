package cam

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"flatsmith/internal/geom"
)

func square(x, y, w, h float64) geom.Contour {
	return geom.Contour{Outer: []geom.Seg{
		geom.LineSeg(geom.Vec{x, y}, geom.Vec{x + w, y}),
		geom.LineSeg(geom.Vec{x + w, y}, geom.Vec{x + w, y + h}),
		geom.LineSeg(geom.Vec{x + w, y + h}, geom.Vec{x, y + h}),
		geom.LineSeg(geom.Vec{x, y + h}, geom.Vec{x, y}),
	}}
}

func plateWithHole() Part {
	c := square(0, 0, 100, 100)
	c.Holes = [][]geom.Seg{{geom.CircleSeg(geom.Vec{40, 40}, 12)}}
	return Part{ID: "p", Name: "plate", Contours: []geom.Contour{c}}
}

func TestMoveJSONKeepsBothAxes(t *testing.T) {
	prog := Plan([]Part{plateWithHole()}, Config{LeadIn: 4, LeadOut: 1.5, SheetW: 120, SheetH: 120})
	raw, err := json.Marshal(prog.Moves)
	if err != nil {
		t.Fatal(err)
	}
	var moves []map[string]any
	if err := json.Unmarshal(raw, &moves); err != nil {
		t.Fatal(err)
	}
	var lead map[string]any
	for _, m := range moves {
		if m["kind"] == "leadin" {
			lead = m
			break
		}
	}
	if lead == nil {
		t.Fatal("no lead-in")
	}
	for _, key := range []string{"x1", "y1", "x2", "y2"} {
		if _, ok := lead[key].(float64); !ok {
			t.Fatalf("lead-in missing %s: %s", key, raw)
		}
	}
	if !strings.Contains(string(raw), `"x1"`) || !strings.Contains(string(raw), `"y1"`) {
		t.Fatal(string(raw))
	}
}

func TestHolesFirstAndLeadSides(t *testing.T) {
	prog := Plan([]Part{plateWithHole()}, Config{
		LeadIn: 4, LeadOut: 1.5, TabCount: 0, SheetW: 120, SheetH: 120,
	})
	if prog.PierceCount != 2 {
		t.Fatalf("pierces %d moves %d warnings %v", prog.PierceCount, len(prog.Moves), prog.Warnings)
	}
	var holePierce, outerPierce *Move
	holeSeq, outerSeq := 0, 0
	for i := range prog.Moves {
		m := &prog.Moves[i]
		if !m.Pierce {
			continue
		}
		// The pierce move is the lead-in; its start is the pierce point.
		pt := geom.Vec{m.X1, m.Y1}
		if geom.RayCast(circle(40, 40, 12), pt) {
			holePierce = m
			holeSeq = m.Seq
		} else {
			outerPierce = m
			outerSeq = m.Seq
		}
	}
	if holePierce == nil || outerPierce == nil {
		t.Fatal("missing pierce classification")
	}
	if holeSeq >= outerSeq {
		t.Fatalf("hole seq %d outer seq %d", holeSeq, outerSeq)
	}
	op := geom.Vec{outerPierce.X1, outerPierce.Y1}
	if op.X > -0.01 && op.X < 100.01 && op.Y > -0.01 && op.Y < 100.01 {
		t.Fatalf("outer pierce %v should be outside the plate", op)
	}
	if prog.CutLength < 100 {
		t.Fatalf("cut length %v", prog.CutLength)
	}
}

func circle(cx, cy, r float64) []geom.Vec {
	n := 64
	pts := make([]geom.Vec, n)
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		pts[i] = geom.Vec{cx + r*math.Cos(a), cy + r*math.Sin(a)}
	}
	return pts
}

func TestMicroTabsShortenTheCut(t *testing.T) {
	plain := Plan([]Part{{Name: "s", Contours: []geom.Contour{square(0, 0, 100, 80)}}}, Config{
		LeadIn: 3, LeadOut: 1, TabCount: 0, SheetW: 140, SheetH: 120,
	})
	tabbed := Plan([]Part{{Name: "s", Contours: []geom.Contour{square(0, 0, 100, 80)}}}, Config{
		LeadIn: 3, LeadOut: 1, TabCount: 2, TabWidth: 2, SheetW: 140, SheetH: 120,
	})
	if tabbed.CutLength > plain.CutLength-3 {
		t.Fatalf("tabs did not remove material: plain %.2f tabbed %.2f", plain.CutLength, tabbed.CutLength)
	}
	tabs := 0
	for _, m := range tabbed.Moves {
		if m.Kind == "tab" {
			tabs++
		}
	}
	if tabs < 2 {
		t.Fatalf("tab rapids %d", tabs)
	}
}

func TestCommonLine(t *testing.T) {
	a := Part{Name: "A", Contours: []geom.Contour{square(0, 0, 50, 30)}}
	b := Part{Name: "B", Contours: []geom.Contour{square(50, 0, 40, 30)}}
	prog := Plan([]Part{a, b}, Config{LeadIn: 2, LeadOut: 1, CommonLine: true, SheetW: 120, SheetH: 60})
	if prog.CommonLineLength < 25 {
		t.Fatalf("common length %.2f", prog.CommonLineLength)
	}
	commons := 0
	for _, m := range prog.Moves {
		if m.Common || m.Kind == "common" {
			commons++
		}
	}
	if commons == 0 {
		t.Fatal("expected a common-line rapid")
	}
}

func TestKerfGrowsTheOuterPath(t *testing.T) {
	prog := Plan([]Part{{Name: "s", Contours: []geom.Contour{square(0, 0, 100, 100)}}}, Config{
		Kerf: 2, LeadIn: 3, LeadOut: 1, TabCount: 0, SheetW: 130, SheetH: 130,
	})
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, m := range prog.Moves {
		if m.Kind != "cut" && m.Kind != "leadout" {
			continue
		}
		for _, p := range []geom.Vec{{m.X1, m.Y1}, {m.X2, m.Y2}} {
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
		}
	}
	if minX > -0.6 || minY > -0.6 || maxX < 100.6 || maxY < 100.6 {
		t.Fatalf("kerf bbox %.2f,%.2f–%.2f,%.2f", minX, minY, maxX, maxY)
	}
}
