package post

import (
	"strings"
	"testing"

	"flatsmith/internal/cam"
	"flatsmith/internal/dxf"
	"flatsmith/internal/geom"
	"flatsmith/internal/punch"
)

func plate() cam.Part {
	c := geom.Contour{
		Outer: []geom.Seg{
			geom.LineSeg(geom.Vec{0, 0}, geom.Vec{80, 0}),
			geom.LineSeg(geom.Vec{80, 0}, geom.Vec{80, 50}),
			geom.LineSeg(geom.Vec{80, 50}, geom.Vec{0, 50}),
			geom.LineSeg(geom.Vec{0, 50}, geom.Vec{0, 0}),
		},
		Holes: [][]geom.Seg{{geom.CircleSeg(geom.Vec{30, 25}, 8)}},
	}
	return cam.Part{Name: "plate", Contours: []geom.Contour{c}}
}

func TestLaserAndPlasmaDialects(t *testing.T) {
	prog := cam.Plan([]cam.Part{plate()}, cam.Config{LeadIn: 3, LeadOut: 1, SheetW: 100, SheetH: 80})
	sh := []Sheet{{Index: 1, Width: 100, Height: 80, Moves: prog.Moves}}
	laser := Program(LaserISO(), sh, 0.4)
	for _, tok := range []string{"G21", "G00", "G01", "M03", "G04", "M05", "M30", "G90"} {
		if !strings.Contains(laser, tok) {
			t.Fatalf("laser program missing %s\n%s", tok, laser)
		}
	}
	if !strings.Contains(laser, "G02") && !strings.Contains(laser, "G03") {
		t.Fatal("expected an arc move for the circular hole")
	}
	plasma := Program(PlasmaISO(), sh, 0.4)
	for _, tok := range []string{"M07", "M08", "M09"} {
		if !strings.Contains(plasma, tok) {
			t.Fatalf("plasma program missing %s", tok)
		}
	}
	sec := LaserISO().CycleSeconds(Stats{
		CutLength: prog.CutLength, RapidLength: prog.RapidLength, Pierces: prog.PierceCount,
	})
	if sec < 1 || sec > 120 {
		t.Fatalf("cycle %.2f s", sec)
	}
}

func TestPunchProgramAndNestDXF(t *testing.T) {
	c := geom.Contour{
		Outer: []geom.Seg{
			geom.LineSeg(geom.Vec{0, 0}, geom.Vec{40, 0}),
			geom.LineSeg(geom.Vec{40, 0}, geom.Vec{40, 40}),
			geom.LineSeg(geom.Vec{40, 40}, geom.Vec{0, 40}),
			geom.LineSeg(geom.Vec{0, 40}, geom.Vec{0, 0}),
		},
		Holes: [][]geom.Seg{{geom.CircleSeg(geom.Vec{20, 20}, 5)}},
	}
	hits := punch.Assign([]punch.Part{{Name: "p", Contours: []geom.Contour{c}}}, nil)
	g := Program(TurretISO(), []Sheet{{Index: 1, Width: 80, Height: 80, Hits: hits.Hits}}, 0.2)
	if !strings.Contains(g, "M06") || !strings.Contains(g, "M12") {
		t.Fatalf("punch program missing tool change or hit\n%s", g)
	}
	raw := NestDXF([]Sheet{{
		Index: 1, Width: 80, Height: 80,
		Parts:   []PartGeom{{Name: "p", Contours: []geom.Contour{c}}},
		Remnant: []geom.Vec{{0, 0}, {20, 0}, {20, 10}},
		Moves:   []cam.Move{{Kind: "leadin", X1: -3, Y1: 0, X2: 0, Y2: 0}},
	}})
	doc, err := dxf.ParseBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Entities) < 4 {
		t.Fatalf("nest dxf entities %d", len(doc.Entities))
	}
}
