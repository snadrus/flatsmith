package job

import (
	"encoding/json"
	"strings"
	"testing"

	"flatsmith/internal/dxf"
)

func squareDXF(w, h float64) string {
	wr := dxf.NewWriter()
	wr.Rect("OUTER", 0, 0, w, h)
	wr.Circle("HOLE", w/2, h/2, 4)
	return string(wr.Bytes())
}

func TestSquaresNestWithoutOverlap(t *testing.T) {
	res, err := Execute(Request{
		SheetW: 100, SheetH: 50, Margin: 0, Spacing: 0, Kerf: 0,
		Rotation: "free", Machine: "laser",
		LeadIn: 3, LeadOut: 1, TabCount: 0, CommonLine: true, IncludeDXF: true,
		Parts: []InputPart{{
			Name: "pad", Qty: 2, Format: "dxf", Data: squareDXF(50, 50),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.SheetCount != 1 {
		t.Fatalf("sheets %d", res.SheetCount)
	}
	if res.Utilization < 0.95 {
		t.Fatalf("util %.3f", res.Utilization)
	}
	if res.PierceCount < 2 {
		t.Fatalf("pierces %d", res.PierceCount)
	}
	for _, tok := range []string{"G21", "G00", "G01", "M03", "M05"} {
		if !strings.Contains(res.GCode, tok) {
			t.Fatalf("gcode missing %s", tok)
		}
	}
	if !strings.Contains(res.DXF, "LWPOLYLINE") && !strings.Contains(res.DXF, "LINE") {
		t.Fatal("dxf export empty")
	}
	holeSeq, outerSeq := 0, 0
	for _, m := range res.Sheets[0].Moves {
		if m.Kind != "cut" {
			continue
		}
		if m.Arc && (holeSeq == 0 || m.Seq < holeSeq) {
			holeSeq = m.Seq
		}
		if !m.Arc && (outerSeq == 0 || m.Seq < outerSeq) {
			outerSeq = m.Seq
		}
	}
	if holeSeq == 0 || outerSeq == 0 || holeSeq >= outerSeq {
		t.Fatalf("hole seq %d outer seq %d", holeSeq, outerSeq)
	}
}

func TestPunchHitsAndBadInput(t *testing.T) {
	res, err := Execute(Request{
		SheetW: 80, SheetH: 80, Margin: 2, Spacing: 2, Kerf: 0,
		Rotation: "lock", Machine: "punch",
		Parts: []InputPart{{Name: "pad", Qty: 1, Format: "dxf", Data: squareDXF(40, 40)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.HitCount < 2 || res.ToolChanges < 1 {
		t.Fatalf("hits %d changes %d", res.HitCount, res.ToolChanges)
	}
	if !strings.Contains(res.GCode, "M06") || !strings.Contains(res.GCode, "M12") {
		t.Fatal(res.GCode)
	}
	plasma, err := Execute(Request{
		SheetW: 80, SheetH: 80, Margin: 2, Spacing: 2, Kerf: 1.6,
		Rotation: "lock", Machine: "plasma", LeadIn: 3, LeadOut: 1, TabCount: 0,
		Parts: []InputPart{{Name: "pad", Qty: 1, Format: "dxf", Data: squareDXF(40, 40)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{"M07", "M08", "M09"} {
		if !strings.Contains(plasma.GCode, tok) {
			t.Fatalf("plasma missing %s", tok)
		}
	}
	if _, err := Execute(Request{SheetW: 10, SheetH: 10, Margin: 8, Machine: "laser", Rotation: "free"}); err == nil {
		t.Fatal("expected margin error")
	}
	raw := Dispatch("import", `{"name":"nope.dxf","data":"not a dxf"}`)
	var preview map[string]any
	if err := json.Unmarshal([]byte(raw), &preview); err != nil {
		t.Fatal(err)
	}
	if preview["error"] == nil {
		t.Fatalf("import should fail: %s", raw)
	}
}

func TestBundledSamplesNest(t *testing.T) {
	opt := DefaultOptions()
	opt.IncludeDXF = true
	opt.UseSamples = true
	res, err := Execute(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("sheets %d util %.1f%% cut %.0f mm pierces %d cycle %.1fs remnant %.0f mm² common %.0f",
		res.SheetCount, res.Utilization*100, res.CutLength, res.PierceCount, res.CycleSec, res.RemnantArea, res.CommonLineLength)
	if res.SheetCount < 1 || res.SheetCount > 3 {
		t.Fatalf("sheets %d util %.3f", res.SheetCount, res.Utilization)
	}
	if res.Utilization < 0.25 {
		t.Fatalf("util %.3f on %d sheets", res.Utilization, res.SheetCount)
	}
	if res.PierceCount < 8 || res.CutLength < 1000 {
		t.Fatalf("pierces %d cut %.0f", res.PierceCount, res.CutLength)
	}
	if res.CycleSec < 5 {
		t.Fatalf("cycle %.2f", res.CycleSec)
	}
	grainOK := false
	for _, sh := range res.Sheets {
		if sh.RemnantArea <= 0 && sh.Utilization < 0.97 {
			t.Fatalf("sheet %d remnant %.1f util %.3f", sh.Index, sh.RemnantArea, sh.Utilization)
		}
		for _, p := range sh.Parts {
			if p.Name == "Enclosure panel" {
				grainOK = p.Rotation == 0 || p.Rotation == 180
				if !grainOK {
					t.Fatalf("enclosure rotation %.1f", p.Rotation)
				}
			}
			if len(p.Rings) < 2 {
				t.Fatalf("%s rings %d", p.Name, len(p.Rings))
			}
		}
	}
	if !grainOK {
		t.Fatal("enclosure was not placed")
	}
	if !strings.Contains(res.GCode, "G21") || len(res.DXF) < 100 {
		t.Fatal("missing post output")
	}
}
