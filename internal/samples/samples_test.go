package samples

import (
	"testing"
)

func TestCatalogHasIndustrialParts(t *testing.T) {
	parts, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 8 {
		t.Fatalf("parts %d", len(parts))
	}
	wantHoles := map[string]int{
		"L-bracket":        4,
		"Gusset":           1,
		"Enclosure panel":  10,
		"Slotted plate":    7,
		"Irregular flange": 7,
		"Corner stiffener": 3,
		"Vent cover":       14,
		"Motor mount":      5,
	}
	seenSVG := false
	for _, p := range parts {
		if p.Model.Area < 1000 {
			t.Fatalf("%s area %.1f", p.Name, p.Model.Area)
		}
		if len(p.Model.Contours) != 1 {
			t.Fatalf("%s contours %d (a hole may sit outside the outer)", p.Name, len(p.Model.Contours))
		}
		holes := 0
		for _, c := range p.Model.Contours {
			holes += len(c.Holes)
		}
		if holes != wantHoles[p.Name] {
			t.Fatalf("%s holes %d want %d", p.Name, holes, wantHoles[p.Name])
		}
		if p.Format == "svg" {
			seenSVG = true
		}
		if p.Model.BBox.Width() < 10 || p.Model.BBox.Height() < 10 {
			t.Fatalf("%s bbox", p.Name)
		}
	}
	if !seenSVG {
		t.Fatal("expected an SVG sample")
	}
}
