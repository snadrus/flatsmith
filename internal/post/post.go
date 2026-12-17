// Package post writes readable ISO laser, plasma, and turret-punch programs
// plus a DXF of the nested sheets.
package post

import (
	"fmt"
	"math"
	"strings"

	"flatsmith/internal/cam"
	"flatsmith/internal/dxf"
	"flatsmith/internal/geom"
	"flatsmith/internal/punch"
)

// Dialect selects M-codes and feeds.
type Dialect string

const (
	Laser  Dialect = "laser"
	Plasma Dialect = "plasma"
	Turret Dialect = "punch"
)

// Profile is the machine the post writes for.
type Profile struct {
	Dialect   Dialect
	Feed      float64 // mm/min
	Rapid     float64
	PierceSec float64
	HitSec    float64
	ChangeSec float64
}

// LaserISO is a generic Fanuc/ISO laser: M03 on, G04 pierce, M05 off.
func LaserISO() Profile {
	return Profile{Dialect: Laser, Feed: 4000, Rapid: 30000, PierceSec: 0.30, HitSec: 0, ChangeSec: 0}
}

// PlasmaISO is a generic plasma torch: M07 pierce, M08 cut, M09 off.
func PlasmaISO() Profile {
	return Profile{Dialect: Plasma, Feed: 2200, Rapid: 20000, PierceSec: 0.80}
}

// TurretISO fires M12 after an M06 tool change.
func TurretISO() Profile {
	return Profile{Dialect: Turret, Feed: 0, Rapid: 40000, HitSec: 0.12, ChangeSec: 2.5}
}

// ProfileFor returns the built-in profile for a machine name.
func ProfileFor(machine string) Profile {
	switch strings.ToLower(machine) {
	case "plasma":
		return PlasmaISO()
	case "punch", "turret":
		return TurretISO()
	default:
		return LaserISO()
	}
}

// Sheet is one plate's posted geometry.
type Sheet struct {
	Index   int
	Width   float64
	Height  float64
	Moves   []cam.Move
	Hits    []punch.Hit
	Remnant []geom.Vec
	Parts   []PartGeom
}

// PartGeom is a placed part outline, already in sheet coordinates.
type PartGeom struct {
	Name     string
	Contours []geom.Contour
}

// Stats are the cycle-time inputs.
type Stats struct {
	CutLength   float64
	RapidLength float64
	Pierces     int
	Hits        int
	ToolChanges int
}

// CycleSeconds estimates time from the profile and the stats.
func (p Profile) CycleSeconds(s Stats) float64 {
	t := 0.0
	if p.Feed > 0 {
		t += s.CutLength / p.Feed * 60
	}
	if p.Rapid > 0 {
		t += s.RapidLength / p.Rapid * 60
	}
	t += float64(s.Pierces) * p.PierceSec
	t += float64(s.Hits)*p.HitSec + float64(s.ToolChanges)*p.ChangeSec
	return t
}

// Program writes one G-code file covering every sheet.
func Program(p Profile, sheets []Sheet, util float64) string {
	var b strings.Builder
	b.WriteString("%\n")
	b.WriteString("O1000\n")
	b.WriteString("(FLATSMITH)\n")
	fmt.Fprintf(&b, "(MACHINE %s)\n", strings.ToUpper(string(p.Dialect)))
	b.WriteString("(UNITS MM)\n")
	fmt.Fprintf(&b, "(SHEETS %d)\n", len(sheets))
	if util > 0 {
		fmt.Fprintf(&b, "(UTILIZATION %.1f%%)\n", util*100)
	}
	b.WriteString("G21\nG90\nG17\nG94\n")
	for i, sh := range sheets {
		fmt.Fprintf(&b, "(SHEET %d OF %d  %.0f X %.0f)\n", sh.Index, len(sheets), sh.Width, sh.Height)
		if i > 0 {
			b.WriteString("M00 (LOAD NEXT SHEET)\n")
		}
		switch p.Dialect {
		case Turret:
			writePunch(&b, p, sh)
		case Plasma:
			writeCut(&b, p, sh, true)
		default:
			writeCut(&b, p, sh, false)
		}
	}
	b.WriteString("M30\n%\n")
	return b.String()
}

func writeCut(b *strings.Builder, p Profile, sh Sheet, plasma bool) {
	laser := false
	part := ""
	for _, m := range sh.Moves {
		if m.Part != part {
			part = m.Part
			fmt.Fprintf(b, "(PART %s)\n", sanitize(part))
		}
		switch m.Kind {
		case "rapid", "tab", "common":
			if laser {
				if plasma {
					b.WriteString("M09 (TORCH OFF)\n")
				} else {
					b.WriteString("M05 (LASER OFF)\n")
				}
				laser = false
			}
			fmt.Fprintf(b, "G00 X%s Y%s", n(m.X2), n(m.Y2))
			if m.Kind == "common" || m.Common {
				b.WriteString(" (COMMON LINE)")
			} else if m.Kind == "tab" {
				b.WriteString(" (MICRO TAB)")
			}
			b.WriteString("\n")
		default:
			if !laser {
				if plasma {
					if m.Pierce {
						b.WriteString("M07 (TORCH ON / PIERCE)\n")
						fmt.Fprintf(b, "G04 X%s (PIERCE DWELL SEC)\n", n(p.PierceSec))
					}
					b.WriteString("M08 (CUT MODE)\n")
				} else {
					b.WriteString("M03 (LASER ON)\n")
					if m.Pierce {
						fmt.Fprintf(b, "G04 X%s (PIERCE DWELL SEC)\n", n(p.PierceSec))
					}
				}
				laser = true
			}
			writeFeed(b, m, p.Feed)
		}
	}
	if laser {
		if plasma {
			b.WriteString("M09 (TORCH OFF)\n")
		} else {
			b.WriteString("M05 (LASER OFF)\n")
		}
	}
}

func writeFeed(b *strings.Builder, m cam.Move, feed float64) {
	if m.Arc && m.R > 0 {
		code := "G03"
		if m.CW {
			code = "G02"
		}
		i := m.CX - m.X1
		j := m.CY - m.Y1
		fmt.Fprintf(b, "%s X%s Y%s I%s J%s F%s\n", code, n(m.X2), n(m.Y2), n(i), n(j), n(feed))
		return
	}
	fmt.Fprintf(b, "G01 X%s Y%s F%s\n", n(m.X2), n(m.Y2), n(feed))
}

func writePunch(b *strings.Builder, p Profile, sh Sheet) {
	station := -1
	for _, h := range sh.Hits {
		if h.Station != station {
			fmt.Fprintf(b, "M06 T%s (%s %s %.2f", itoa(h.Station), sanitize(h.Tool), strings.ToUpper(h.Shape), h.W)
			if h.Shape != "round" && h.Shape != "nibble" {
				fmt.Fprintf(b, " X %.2f", h.H)
			}
			b.WriteString(")\n")
			station = h.Station
		}
		fmt.Fprintf(b, "G00 X%s Y%s\n", n(h.X), n(h.Y))
		b.WriteString("M12 (PUNCH)\n")
	}
	_ = p
}

func n(v float64) string {
	if math.Abs(v) < 5e-4 {
		v = 0
	}
	return fmt.Sprintf("%.3f", v)
}

func itoa(n int) string {
	return fmt.Sprintf("%02d", n)
}

func sanitize(s string) string {
	s = strings.ReplaceAll(s, "(", " ")
	s = strings.ReplaceAll(s, ")", " ")
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == '%' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return "PART"
	}
	return s
}

// NestDXF writes every sheet side by side: outlines, holes, remnant, sheet border.
func NestDXF(sheets []Sheet) []byte {
	w := dxf.NewWriter()
	for i, sh := range sheets {
		ox := float64(i) * (sh.Width + 80)
		w.LWPoly("SHEET", true, []dxf.Vertex{
			{X: ox, Y: 0},
			{X: ox + sh.Width, Y: 0},
			{X: ox + sh.Width, Y: sh.Height},
			{X: ox, Y: sh.Height},
		})
		for _, p := range sh.Parts {
			for _, c := range p.Contours {
				writeLoop(w, "PART", c.Outer, ox, 0)
				for _, h := range c.Holes {
					writeLoop(w, "HOLE", h, ox, 0)
				}
			}
		}
		if len(sh.Remnant) >= 3 {
			verts := make([]dxf.Vertex, len(sh.Remnant))
			for i, p := range sh.Remnant {
				verts[i] = dxf.Vertex{X: p.X + ox, Y: p.Y}
			}
			w.LWPoly("REMNANT", true, verts)
		}
		for _, m := range sh.Moves {
			if m.Kind != "leadin" {
				continue
			}
			w.Line("LEAD", m.X1+ox, m.Y1, m.X2+ox, m.Y2)
		}
	}
	return w.Bytes()
}

func writeLoop(w *dxf.Writer, layer string, segs []geom.Seg, ox, oy float64) {
	for _, s := range segs {
		switch s.Kind {
		case geom.Arc:
			a0 := math.Atan2(s.A.Y-s.Center.Y, s.A.X-s.Center.X) * 180 / math.Pi
			a1 := math.Atan2(s.B.Y-s.Center.Y, s.B.X-s.Center.X) * 180 / math.Pi
			if s.IsFullCircle() {
				w.Circle(layer, s.Center.X+ox, s.Center.Y+oy, s.Radius)
				continue
			}
			if s.Sweep < 0 {
				// DXF arcs are CCW from start to end. Swap so the sweep stays CCW.
				a0, a1 = a1, a0
			}
			w.Arc(layer, s.Center.X+ox, s.Center.Y+oy, s.Radius, a0, a1)
		default:
			w.Line(layer, s.A.X+ox, s.A.Y+oy, s.B.X+ox, s.B.Y+oy)
		}
	}
}
