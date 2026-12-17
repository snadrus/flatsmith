// Package samples builds the bundled industrial flat patterns.
// The generators are the source of truth; export-samples writes samples/ for people.
package samples

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"flatsmith/internal/dxf"
	"flatsmith/internal/model"
)

// Part is one bundled flat pattern.
type Part struct {
	Name   string
	File   string
	Format string // dxf or svg
	Qty    int
	Grain  bool
	Note   string
	Source string
	Model  model.Part
}

const gussetSVG = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="180mm" height="140mm" viewBox="0 0 180 140">
  <polygon points="0,0 180,0 0,140" fill="none" stroke="#222"/>
  <circle cx="46" cy="32" r="9" fill="none" stroke="#222"/>
</svg>
`

var (
	once sync.Once
	all  []Part
	err  error
)

// All parses the bundled parts. The slice is cached.
func All() ([]Part, error) {
	once.Do(func() {
		specs := []struct {
			name, file, format, note string
			qty                      int
			grain                    bool
			data                     []byte
		}{
			{"L-bracket", "l-bracket.dxf", "dxf", "120 mm bracket, three M10 holes and a slot", 6, false, lBracket()},
			{"Gusset", "gusset.svg", "svg", "Triangular gusset with a lightening hole", 4, false, []byte(gussetSVG)},
			{"Enclosure panel", "enclosure-panel.dxf", "dxf", "400×260 panel, window, knockouts, corner holes", 1, true, enclosure()},
			{"Slotted plate", "slotted-plate.dxf", "dxf", "240×90 plate with three adjustment slots", 3, false, slotted()},
			{"Irregular flange", "irregular-flange.dxf", "dxf", "Shouldered flange, bore and six-bolt circle", 2, false, flange()},
			{"Corner stiffener", "corner-stiffener.dxf", "dxf", "Chamfered 80 mm stiffener, three holes", 6, false, stiffener()},
			{"Vent cover", "vent-cover.dxf", "dxf", "Radiused cover, handle slot and hole grid", 2, false, vent()},
			{"Motor mount", "motor-mount.dxf", "dxf", "Chamfered mount, bore, bolts and cable notch", 2, false, motor()},
		}
		for _, s := range specs {
			var p model.Part
			var e error
			if s.format == "svg" {
				p, e = model.FromSVG(s.name, s.data)
			} else {
				p, e = model.FromDXF(s.name, s.data)
			}
			if e != nil {
				err = fmt.Errorf("samples: %s: %w", s.name, e)
				return
			}
			all = append(all, Part{
				Name: s.name, File: s.file, Format: s.format, Qty: s.qty, Grain: s.grain,
				Note: s.note, Source: string(s.data), Model: p,
			})
		}
	})
	return all, err
}

// WriteDir writes every sample next to the names in Catalog.
func WriteDir(dir string) error {
	parts, err := All()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, p := range parts {
		if err := os.WriteFile(filepath.Join(dir, p.File), []byte(p.Source), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func lBracket() []byte {
	w := dxf.NewWriter()
	w.LWPoly("OUTER", true, []dxf.Vertex{
		{X: 0, Y: 0}, {X: 120, Y: 0}, {X: 120, Y: 28},
		{X: 28, Y: 28}, {X: 28, Y: 120}, {X: 0, Y: 120},
	})
	w.Circle("HOLE", 14, 14, 5)
	w.Circle("HOLE", 14, 106, 5)
	w.Circle("HOLE", 106, 14, 5)
	w.LWPoly("SLOT", true, slotX(64, 14, 26, 8))
	return w.Bytes()
}

func enclosure() []byte {
	w := dxf.NewWriter()
	w.Rect("OUTER", 0, 0, 400, 260)
	w.Rect("WINDOW", 36, 85, 200, 90)
	for _, c := range [][2]float64{{70, 42}, {150, 42}, {330, 42}, {330, 214}} {
		w.Circle("KNOCKOUT", c[0], c[1], 11)
	}
	for _, c := range [][2]float64{{14, 14}, {386, 14}, {14, 246}, {386, 246}} {
		w.Circle("HOLE", c[0], c[1], 3.2)
	}
	w.LWPoly("SLOT", true, slotX(300, 130, 36, 10))
	return w.Bytes()
}

func slotted() []byte {
	w := dxf.NewWriter()
	w.Rect("OUTER", 0, 0, 240, 90)
	for _, x := range []float64{45, 120, 195} {
		w.LWPoly("SLOT", true, slotY(x, 45, 48, 12))
	}
	for _, c := range [][2]float64{{14, 14}, {226, 14}, {14, 76}, {226, 76}} {
		w.Circle("HOLE", c[0], c[1], 4.2)
	}
	return w.Bytes()
}

func flange() []byte {
	w := dxf.NewWriter()
	// Open lines and arcs. The healer closes them into one outer.
	w.Line("OUTER", 0, 0, 190, 0)
	w.Line("OUTER", 190, 0, 190, 55)
	w.Arc("OUTER", 150, 55, 40, 0, 90)
	w.Line("OUTER", 150, 95, 40, 95)
	w.Arc("OUTER", 40, 55, 40, 90, 180)
	w.Line("OUTER", 0, 55, 0, 0)
	w.Circle("BORE", 95, 48, 15)
	for i := 0; i < 6; i++ {
		a := float64(i) * math.Pi / 3
		w.Circle("BOLT", 95+26*math.Cos(a), 48+26*math.Sin(a), 4.2)
	}
	return w.Bytes()
}

func stiffener() []byte {
	w := dxf.NewWriter()
	w.LWPoly("OUTER", true, []dxf.Vertex{
		{X: 0, Y: 0}, {X: 68, Y: 0}, {X: 80, Y: 12}, {X: 80, Y: 20},
		{X: 20, Y: 20}, {X: 20, Y: 80}, {X: 0, Y: 80},
	})
	w.Circle("HOLE", 10, 10, 3.5)
	w.Circle("HOLE", 10, 66, 3.5)
	w.Circle("HOLE", 62, 10, 3.5)
	return w.Bytes()
}

func vent() []byte {
	w := dxf.NewWriter()
	const b = 0.41421356237 // tan(π/8), a quarter-circle bulge
	w.LWPoly("OUTER", true, []dxf.Vertex{
		{X: 16, Y: 0},
		{X: 264, Y: 0, Bulge: b},
		{X: 280, Y: 16},
		{X: 280, Y: 144, Bulge: b},
		{X: 264, Y: 160},
		{X: 16, Y: 160, Bulge: b},
		{X: 0, Y: 144},
		{X: 0, Y: 16, Bulge: b},
	})
	w.LWPoly("SLOT", true, slotX(140, 128, 96, 14))
	for _, x := range []float64{48, 140, 232} {
		for _, y := range []float64{32, 64, 96} {
			w.Circle("HOLE", x, y, 4)
		}
	}
	for _, c := range [][2]float64{{22, 22}, {258, 22}, {22, 138}, {258, 138}} {
		w.Circle("HOLE", c[0], c[1], 3.4)
	}
	return w.Bytes()
}

func motor() []byte {
	w := dxf.NewWriter()
	// Cable notch is part of the outer, not a hole.
	w.LWPoly("OUTER", true, []dxf.Vertex{
		{X: 0, Y: 0}, {X: 58, Y: 0}, {X: 58, Y: 16}, {X: 102, Y: 16}, {X: 102, Y: 0},
		{X: 160, Y: 0}, {X: 160, Y: 132}, {X: 132, Y: 160}, {X: 0, Y: 160},
	})
	w.Circle("BORE", 80, 86, 26)
	for _, c := range [][2]float64{{80 - 40, 86 - 40}, {80 + 40, 86 - 40}, {80 - 40, 86 + 40}, {80 + 40, 86 + 40}} {
		w.Circle("BOLT", c[0], c[1], 5.5)
	}
	return w.Bytes()
}

// slotX is a horizontal obround. length is the overall length, width the overall width.
func slotX(cx, cy, length, width float64) []dxf.Vertex {
	r := width / 2
	straight := length - width
	x0 := cx - straight/2
	x1 := cx + straight/2
	return []dxf.Vertex{
		{X: x0, Y: cy - r},
		{X: x1, Y: cy - r, Bulge: -1},
		{X: x1, Y: cy + r},
		{X: x0, Y: cy + r, Bulge: -1},
	}
}

// slotY is a vertical obround.
func slotY(cx, cy, length, width float64) []dxf.Vertex {
	r := width / 2
	straight := length - width
	y0 := cy - straight/2
	y1 := cy + straight/2
	return []dxf.Vertex{
		{X: cx - r, Y: y0},
		{X: cx - r, Y: y1, Bulge: 1},
		{X: cx + r, Y: y1},
		{X: cx + r, Y: y0, Bulge: 1},
	}
}
