// Package punch assigns turret tools to holes and nibbles perimeters.
package punch

import (
	"math"
	"sort"

	"flatsmith/internal/geom"
)

// Tool is one station in a turret.
type Tool struct {
	ID      string  `json:"id"`
	Shape   string  `json:"shape"` // round, obround, rect, nibble
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Station int     `json:"station"`
}

// Hit is one punch strike.
// Each coordinate has its own tag: a tag on a grouped field applies only to the last name.
type Hit struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Tool    string  `json:"tool"`
	Shape   string  `json:"shape"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	Angle   float64 `json:"angle"`
	Part    string  `json:"part"`
	Station int     `json:"station"`
}

// Plan is the punch preview for one sheet.
type Plan struct {
	Hits        []Hit    `json:"hits"`
	ToolChanges int      `json:"toolChanges"`
	Tools       []string `json:"tools"`
	HitCount    int      `json:"hitCount"`
}

// DefaultLibrary is a small metric turret: rounds, obrounds, rectangles, and a nibble punch.
func DefaultLibrary() []Tool {
	rounds := []float64{3, 4, 5, 6, 8, 10, 12, 16, 20, 25, 30}
	var lib []Tool
	st := 1
	for _, d := range rounds {
		lib = append(lib, Tool{
			ID: formatRound(d), Shape: "round", W: d, H: d, Station: st,
		})
		st++
	}
	type pair struct{ w, h float64 }
	for _, p := range []pair{{6, 20}, {8, 25}, {10, 30}, {12, 40}} {
		lib = append(lib, Tool{ID: formatSlot("OB", p.w, p.h), Shape: "obround", W: p.w, H: p.h, Station: st})
		st++
	}
	for _, p := range []pair{{6, 12}, {10, 20}, {12, 25}, {20, 30}} {
		lib = append(lib, Tool{ID: formatSlot("RE", p.w, p.h), Shape: "rect", W: p.w, H: p.h, Station: st})
		st++
	}
	lib = append(lib, Tool{ID: "NIBBLE-R10", Shape: "nibble", W: 10, H: 10, Station: st})
	return lib
}

func formatRound(d float64) string {
	return "R" + trim(d)
}

func formatSlot(prefix string, w, h float64) string {
	return prefix + trim(w) + "x" + trim(h)
}

func trim(v float64) string {
	s := math.Round(v*100) / 100
	if math.Abs(s-math.Round(s)) < 1e-6 {
		return itoa(int(math.Round(s)))
	}
	return ftoa(s)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func ftoa(v float64) string {
	// one decimal is enough for tool ids
	return trimFloat(v)
}

func trimFloat(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int(v)
	frac := int(math.Round((v - float64(whole)) * 10))
	if frac == 10 {
		whole++
		frac = 0
	}
	s := itoa(whole)
	if frac != 0 {
		s += "." + itoa(frac)
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Part is a placed part in world coordinates.
type Part struct {
	Name     string
	Contours []geom.Contour
}

// Assign punches holes with the largest tool that fits and nibbles everything else.
func Assign(parts []Part, lib []Tool) Plan {
	if len(lib) == 0 {
		lib = DefaultLibrary()
	}
	nibble := lib[len(lib)-1]
	for _, t := range lib {
		if t.Shape == "nibble" {
			nibble = t
			break
		}
	}
	var hits []Hit
	for _, p := range parts {
		for _, c := range p.Contours {
			for _, hole := range c.Holes {
				hits = append(hits, punchLoop(p.Name, hole, true, lib, nibble)...)
			}
			hits = append(hits, punchLoop(p.Name, c.Outer, false, lib, nibble)...)
		}
	}
	hits = orderByTool(hits)
	plan := Plan{Hits: hits, HitCount: len(hits)}
	prev := -1
	for _, h := range hits {
		if h.Station != prev {
			plan.ToolChanges++
			plan.Tools = append(plan.Tools, h.Tool)
			prev = h.Station
		}
	}
	return plan
}

func punchLoop(part string, segs []geom.Seg, hole bool, lib []Tool, nibble Tool) []Hit {
	if circ, ok := asCircle(segs); ok && hole {
		return punchCircle(part, circ, lib, nibble)
	}
	if ob, ok := asObround(segs); ok && hole {
		return punchObround(part, ob, lib, nibble)
	}
	if rc, ok := asRect(segs); ok && hole {
		return punchRect(part, rc, lib, nibble)
	}
	return nibblePolyline(part, segs, nibble, hole)
}

type circleGeom struct {
	c geom.Vec
	r float64
}

type obroundGeom struct {
	c     geom.Vec
	w, h  float64
	angle float64
}

type rectGeom struct {
	c     geom.Vec
	w, h  float64
	angle float64
}

func asCircle(segs []geom.Seg) (circleGeom, bool) {
	if len(segs) == 0 {
		return circleGeom{}, false
	}
	for _, s := range segs {
		if s.Kind != geom.Arc {
			return circleGeom{}, false
		}
	}
	c := segs[0].Center
	r := segs[0].Radius
	sweep := 0.0
	for _, s := range segs {
		if s.Center.Dist(c) > 0.4 || math.Abs(s.Radius-r) > 0.4 {
			return circleGeom{}, false
		}
		sweep += s.Sweep
	}
	if math.Abs(math.Abs(sweep)-2*math.Pi) > 0.15 {
		return circleGeom{}, false
	}
	return circleGeom{c: c, r: r}, true
}

func asRect(segs []geom.Seg) (rectGeom, bool) {
	if len(segs) != 4 {
		return rectGeom{}, false
	}
	var lens [4]float64
	var dirs [4]geom.Vec
	for i, s := range segs {
		if s.Kind != geom.Line {
			return rectGeom{}, false
		}
		d := s.B.Sub(s.A)
		lens[i] = d.Len()
		if lens[i] < 0.5 {
			return rectGeom{}, false
		}
		dirs[i] = d.Mul(1 / lens[i])
	}
	for i := 0; i < 4; i++ {
		if math.Abs(dirs[i].Dot(dirs[(i+1)%4])) > 0.08 {
			return rectGeom{}, false
		}
	}
	if math.Abs(lens[0]-lens[2]) > 0.4 || math.Abs(lens[1]-lens[3]) > 0.4 {
		return rectGeom{}, false
	}
	w, h := lens[0], lens[1]
	ang := math.Atan2(dirs[0].Y, dirs[0].X) * 180 / math.Pi
	c := segs[0].A.Add(segs[2].A).Mul(0.5)
	return rectGeom{c: c, w: w, h: h, angle: ang}, true
}

func asObround(segs []geom.Seg) (obroundGeom, bool) {
	var lines []geom.Seg
	var arcs []geom.Seg
	for _, s := range segs {
		switch s.Kind {
		case geom.Line:
			lines = append(lines, s)
		case geom.Arc:
			arcs = append(arcs, s)
		default:
			return obroundGeom{}, false
		}
	}
	if len(lines) != 2 || len(arcs) != 2 {
		return obroundGeom{}, false
	}
	if math.Abs(math.Abs(arcs[0].Sweep)-math.Pi) > 0.2 || math.Abs(math.Abs(arcs[1].Sweep)-math.Pi) > 0.2 {
		return obroundGeom{}, false
	}
	if math.Abs(arcs[0].Radius-arcs[1].Radius) > 0.3 {
		return obroundGeom{}, false
	}
	d0 := lines[0].B.Sub(lines[0].A)
	d1 := lines[1].B.Sub(lines[1].A)
	if math.Abs(d0.Unit().Cross(d1.Unit())) > 0.08 {
		return obroundGeom{}, false
	}
	r := arcs[0].Radius
	length := math.Max(d0.Len(), d1.Len()) + 2*r
	width := 2 * r
	c := arcs[0].Center.Add(arcs[1].Center).Mul(0.5)
	ang := math.Atan2(d0.Y, d0.X) * 180 / math.Pi
	return obroundGeom{c: c, w: width, h: length, angle: ang}, true
}

func punchCircle(part string, g circleGeom, lib []Tool, nibble Tool) []Hit {
	d := 2 * g.r
	best := Tool{}
	bestD := -1.0
	for _, t := range lib {
		if t.Shape != "round" && t.Shape != "nibble" {
			continue
		}
		td := t.W
		if td <= d+0.25 && td > bestD {
			bestD = td
			best = t
		}
	}
	if best.ID == "" {
		best = nibble
	}
	if math.Abs(best.W-d) <= 0.35 {
		return []Hit{hitAt(part, g.c, best, 0)}
	}
	pathR := g.r - best.W/2
	if pathR < 0.4 {
		return []Hit{hitAt(part, g.c, best, 0)}
	}
	step := best.W * 0.6
	if step < 0.8 {
		step = 0.8
	}
	n := int(math.Ceil(2 * math.Pi * pathR / step))
	if n < 3 {
		n = 3
	}
	var hits []Hit
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		p := geom.Vec{g.c.X + pathR*math.Cos(a), g.c.Y + pathR*math.Sin(a)}
		hits = append(hits, hitAt(part, p, best, 0))
	}
	return hits
}

func punchObround(part string, g obroundGeom, lib []Tool, nibble Tool) []Hit {
	w, h := g.w, g.h
	if h < w {
		w, h = h, w
	}
	best := Tool{}
	bestSlack := math.Inf(1)
	for _, t := range lib {
		if t.Shape != "obround" {
			continue
		}
		tw, th := t.W, t.H
		if th < tw {
			tw, th = th, tw
		}
		if tw <= w+0.4 && th <= h+0.4 {
			slack := (w - tw) + (h - th)
			if slack < bestSlack {
				bestSlack = slack
				best = t
			}
		}
	}
	if best.ID != "" && math.Abs(best.W-w) < 0.5 && math.Abs(math.Max(best.W, best.H)-h) < 0.5 {
		return []Hit{hitAt(part, g.c, best, g.angle)}
	}
	tool := best
	if tool.ID == "" {
		tool = nibble
		if tool.W > w {
			// fall back to the largest round that fits the width
			for _, t := range lib {
				if t.Shape == "round" && t.W <= w+0.2 && (tool.Shape != "round" || t.W > tool.W) {
					tool = t
				}
			}
		}
	}
	return stepAlong(part, g.c, h, w, g.angle, tool)
}

func punchRect(part string, g rectGeom, lib []Tool, nibble Tool) []Hit {
	w, h := g.w, g.h
	best := Tool{}
	bestSlack := math.Inf(1)
	ang := g.angle
	for _, t := range lib {
		if t.Shape != "rect" {
			continue
		}
		// Try both orientations.
		for _, swap := range []bool{false, true} {
			tw, th := t.W, t.H
			if swap {
				tw, th = th, tw
			}
			if tw <= w+0.45 && th <= h+0.45 {
				slack := (w - tw) + (h - th)
				if slack < bestSlack {
					bestSlack = slack
					best = t
					if swap {
						ang = g.angle + 90
					} else {
						ang = g.angle
					}
				}
			}
		}
	}
	if best.ID != "" && bestSlack < 0.8 {
		return []Hit{hitAt(part, g.c, best, ang)}
	}
	tool := nibble
	return stepAlong(part, g.c, math.Max(w, h), math.Min(w, h), g.angle, tool)
}

func stepAlong(part string, c geom.Vec, length, width, angle float64, tool Tool) []Hit {
	step := tool.W * 0.6
	if step < 1 {
		step = 1
	}
	n := int(math.Ceil(length / step))
	if n < 1 {
		n = 1
	}
	rad := angle * math.Pi / 180
	dir := geom.Vec{math.Cos(rad), math.Sin(rad)}
	var hits []Hit
	for i := 0; i < n; i++ {
		off := -length/2 + (float64(i)+0.5)*length/float64(n)
		p := c.Add(dir.Mul(off))
		hits = append(hits, hitAt(part, p, tool, angle))
	}
	return hits
}

func nibblePolyline(part string, segs []geom.Seg, tool Tool, _ bool) []Hit {
	step := tool.W * 0.55
	if step < 1 {
		step = 1
	}
	var hits []Hit
	for _, s := range segs {
		L := s.Length()
		if L < 1e-3 {
			continue
		}
		n := int(math.Ceil(L / step))
		if n < 1 {
			n = 1
		}
		for i := 0; i < n; i++ {
			t := (float64(i) + 0.5) / float64(n)
			p := s.PointAt(t)
			ang := 0.0
			if s.Kind == geom.Line {
				d := s.B.Sub(s.A)
				ang = math.Atan2(d.Y, d.X) * 180 / math.Pi
			}
			hits = append(hits, hitAt(part, p, tool, ang))
		}
	}
	return hits
}

func hitAt(part string, p geom.Vec, t Tool, angle float64) Hit {
	return Hit{
		X: p.X, Y: p.Y, Tool: t.ID, Shape: t.Shape, W: t.W, H: t.H,
		Angle: angle, Part: part, Station: t.Station,
	}
}

func orderByTool(hits []Hit) []Hit {
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Station != hits[j].Station {
			return hits[i].Station < hits[j].Station
		}
		if hits[i].Y != hits[j].Y {
			return hits[i].Y < hits[j].Y
		}
		return hits[i].X < hits[j].X
	})
	return hits
}
