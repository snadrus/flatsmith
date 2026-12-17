// Package dxf reads and writes the ASCII DXF subset flatsmith nests:
// LINE, ARC, CIRCLE, LWPOLYLINE (with bulges), SPLINE, and old-style POLYLINE.
package dxf

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"flatsmith/internal/geom"
)

// Entity is one drawing entity in file units (not yet scaled to millimetres).
type Entity struct {
	Kind         string
	Layer        string
	X1, Y1       float64
	X2, Y2       float64
	Cx, Cy       float64
	R            float64
	A0, A1       float64
	Closed       bool
	Verts        []Vertex
	Degree       int
	Knots        []float64
	Weights      []float64
	Ctrl         []geom.Vec
	Fit          []geom.Vec
	SplineClosed bool
	Flags        int
	Bulge        float64
}

// Vertex is an LWPOLYLINE or POLYLINE vertex.
type Vertex struct {
	X, Y, Bulge float64
}

// Doc is a parsed ASCII DXF.
type Doc struct {
	Units    int // $INSUNITS, 0 if absent
	Entities []Entity
}

// ScaleToMM converts file units into millimetres.
// Unitless drawings are treated as millimetres; the bool reports that assumption.
func ScaleToMM(insunits int) (scale float64, name string, assumed bool) {
	switch insunits {
	case 1:
		return 25.4, "in", false
	case 2:
		return 304.8, "ft", false
	case 4:
		return 1, "mm", false
	case 5:
		return 10, "cm", false
	case 6:
		return 1000, "m", false
	case 7:
		return 1e6, "km", false
	case 8:
		return 25.4e-6, "uin", false
	case 9:
		return 0.0254, "mil", false
	case 10:
		return 914.4, "yd", false
	case 13:
		return 0.001, "um", false
	case 14:
		return 100, "dm", false
	case 15:
		return 10000, "dam", false
	default:
		return 1, "mm", true
	}
}

// ParseBytes parses an ASCII DXF document.
func ParseBytes(b []byte) (*Doc, error) {
	trim := bytes.TrimSpace(b)
	if bytes.HasPrefix(trim, []byte("AutoCAD Binary DXF")) {
		return nil, fmt.Errorf("dxf: binary DXF is not supported")
	}
	return Parse(bytes.NewReader(b))
}

// Parse parses an ASCII DXF stream.
func Parse(r io.Reader) (*Doc, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 32*1024*1024)
	var codes []int
	var vals []string
	lineNo := 0
	for sc.Scan() {
		lineNo++
		codeLine := strings.TrimSpace(sc.Text())
		if !sc.Scan() {
			return nil, fmt.Errorf("dxf: truncated group at line %d (%q)", lineNo, codeLine)
		}
		lineNo++
		val := strings.TrimSpace(sc.Text())
		code, err := strconv.Atoi(codeLine)
		if err != nil {
			return nil, fmt.Errorf("dxf: bad group code %q", codeLine)
		}
		codes = append(codes, code)
		vals = append(vals, val)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return build(codes, vals)
}

func build(codes []int, vals []string) (*Doc, error) {
	doc := &Doc{}
	section := ""
	wantSection := false
	headerVar := ""
	var ent *Entity
	var poly *Entity // open old-style POLYLINE accumulating VERTEX entities

	flush := func() {
		if ent == nil {
			return
		}
		switch ent.Kind {
		case "POLYLINE":
			poly = ent
		case "VERTEX":
			if poly != nil {
				poly.Verts = append(poly.Verts, Vertex{X: ent.X1, Y: ent.Y1, Bulge: ent.Bulge})
			}
		default:
			doc.Entities = append(doc.Entities, *ent)
		}
		ent = nil
	}

	for i := 0; i < len(codes); i++ {
		code, val := codes[i], vals[i]
		if code == 0 {
			switch val {
			case "SECTION":
				flush()
				wantSection = true
			case "ENDSEC":
				flush()
				if poly != nil {
					doc.Entities = append(doc.Entities, *poly)
					poly = nil
				}
				section = ""
			case "EOF":
				flush()
				if poly != nil {
					doc.Entities = append(doc.Entities, *poly)
				}
				return doc, nil
			case "VERTEX":
				flush()
				if section == "ENTITIES" && poly != nil {
					ent = &Entity{Kind: "VERTEX"}
				}
			case "SEQEND":
				flush()
				if poly != nil && section == "ENTITIES" {
					doc.Entities = append(doc.Entities, *poly)
					poly = nil
				}
			case "LINE", "ARC", "CIRCLE", "LWPOLYLINE", "SPLINE", "POLYLINE":
				flush()
				if section == "ENTITIES" {
					ent = &Entity{Kind: val}
				}
			default:
				flush()
			}
			continue
		}
		if wantSection && code == 2 {
			section = val
			wantSection = false
			continue
		}
		if section == "HEADER" {
			if code == 9 {
				headerVar = val
				continue
			}
			if headerVar == "$INSUNITS" && code == 70 {
				n, _ := strconv.Atoi(val)
				doc.Units = n
				headerVar = ""
			}
			continue
		}
		if ent == nil || section != "ENTITIES" {
			continue
		}
		ent.absorb(code, val)
	}
	flush()
	if poly != nil {
		doc.Entities = append(doc.Entities, *poly)
	}
	return doc, nil
}

func (e *Entity) absorb(code int, val string) {
	f, _ := strconv.ParseFloat(val, 64)
	switch e.Kind {
	case "LINE":
		switch code {
		case 8:
			e.Layer = val
		case 10:
			e.X1 = f
		case 20:
			e.Y1 = f
		case 11:
			e.X2 = f
		case 21:
			e.Y2 = f
		}
	case "ARC", "CIRCLE":
		switch code {
		case 8:
			e.Layer = val
		case 10:
			e.Cx = f
		case 20:
			e.Cy = f
		case 40:
			e.R = f
		case 50:
			e.A0 = f
		case 51:
			e.A1 = f
		}
	case "LWPOLYLINE":
		switch code {
		case 8:
			e.Layer = val
		case 70:
			n, _ := strconv.Atoi(strings.TrimSpace(val))
			e.Flags = n
			e.Closed = n&1 == 1
		case 10:
			e.Verts = append(e.Verts, Vertex{X: f})
		case 20:
			if n := len(e.Verts); n > 0 {
				e.Verts[n-1].Y = f
			}
		case 42:
			if n := len(e.Verts); n > 0 {
				e.Verts[n-1].Bulge = f
			}
		}
	case "POLYLINE":
		switch code {
		case 8:
			e.Layer = val
		case 70:
			n, _ := strconv.Atoi(strings.TrimSpace(val))
			e.Flags = n
			e.Closed = n&1 == 1
		}
	case "VERTEX":
		switch code {
		case 10:
			e.X1 = f
		case 20:
			e.Y1 = f
		case 42:
			e.Bulge = f
		}
	case "SPLINE":
		switch code {
		case 8:
			e.Layer = val
		case 70:
			n, _ := strconv.Atoi(strings.TrimSpace(val))
			e.Flags = n
			e.SplineClosed = n&1 == 1
		case 71:
			e.Degree = int(f)
		case 40:
			e.Knots = append(e.Knots, f)
		case 41:
			e.Weights = append(e.Weights, f)
		case 10:
			e.Ctrl = append(e.Ctrl, geom.Vec{X: f})
		case 20:
			if n := len(e.Ctrl); n > 0 {
				e.Ctrl[n-1].Y = f
			}
		case 11:
			e.Fit = append(e.Fit, geom.Vec{X: f})
		case 21:
			if n := len(e.Fit); n > 0 {
				e.Fit[n-1].Y = f
			}
		}
	}
}

// Segments converts one entity into path segments in millimetres.
// closed is true when the entity is already a closed loop (circle, closed polyline, closed spline).
func (e Entity) Segments(scale float64) (segs []geom.Seg, closed bool, err error) {
	if scale == 0 {
		scale = 1
	}
	sc := func(v float64) float64 { return v * scale }
	pt := func(x, y float64) geom.Vec { return geom.Vec{sc(x), sc(y)} }
	switch e.Kind {
	case "LINE":
		a, b := pt(e.X1, e.Y1), pt(e.X2, e.Y2)
		if a.Dist(b) < 1e-9 {
			return nil, false, nil
		}
		return []geom.Seg{geom.LineSeg(a, b)}, false, nil
	case "CIRCLE":
		if e.R <= 0 {
			return nil, false, fmt.Errorf("dxf: circle with radius %v", e.R)
		}
		return []geom.Seg{geom.CircleSeg(pt(e.Cx, e.Cy), sc(e.R))}, true, nil
	case "ARC":
		if e.R <= 0 {
			return nil, false, fmt.Errorf("dxf: arc with radius %v", e.R)
		}
		s := geom.ArcFromAngles(pt(e.Cx, e.Cy), sc(e.R), e.A0, e.A1)
		return []geom.Seg{s}, math.Abs(math.Abs(s.Sweep)-2*math.Pi) < 1e-3, nil
	case "LWPOLYLINE", "POLYLINE":
		return polySegs(e.Verts, e.Closed, scale)
	case "SPLINE":
		return splineSegs(e, scale)
	default:
		return nil, false, nil
	}
}

func polySegs(verts []Vertex, closed bool, scale float64) ([]geom.Seg, bool, error) {
	if len(verts) < 2 {
		return nil, false, nil
	}
	n := len(verts)
	last := n - 1
	if closed {
		last = n
	}
	var segs []geom.Seg
	for i := 0; i < last; i++ {
		a := verts[i]
		b := verts[(i+1)%n]
		p1 := geom.Vec{a.X * scale, a.Y * scale}
		p2 := geom.Vec{b.X * scale, b.Y * scale}
		if p1.Dist(p2) < 1e-9 && math.Abs(a.Bulge) < 1e-12 {
			continue
		}
		segs = append(segs, geom.SegFromBulge(p1, p2, a.Bulge))
	}
	return segs, closed, nil
}

func splineSegs(e Entity, scale float64) ([]geom.Seg, bool, error) {
	if len(e.Ctrl) >= 2 && e.Degree >= 1 && len(e.Knots) >= len(e.Ctrl)+e.Degree+1 {
		n := len(e.Ctrl) * 8
		if n < 16 {
			n = 16
		}
		if n > 256 {
			n = 256
		}
		ctrl := make([]geom.Vec, len(e.Ctrl))
		for i, p := range e.Ctrl {
			ctrl[i] = geom.Vec{p.X * scale, p.Y * scale}
		}
		pts, err := geom.BSpline(e.Degree, e.Knots, ctrl, e.Weights, n)
		if err != nil {
			return nil, false, fmt.Errorf("dxf: %w", err)
		}
		return polylineSegs(pts, e.SplineClosed), e.SplineClosed, nil
	}
	if len(e.Fit) >= 2 {
		pts := make([]geom.Vec, len(e.Fit))
		for i, p := range e.Fit {
			pts[i] = geom.Vec{p.X * scale, p.Y * scale}
		}
		return polylineSegs(pts, e.SplineClosed), e.SplineClosed, nil
	}
	return nil, false, fmt.Errorf("dxf: spline has no usable control or fit points")
}

func polylineSegs(pts []geom.Vec, closed bool) []geom.Seg {
	if len(pts) < 2 {
		return nil
	}
	n := len(pts) - 1
	if closed {
		n = len(pts)
	}
	var segs []geom.Seg
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%len(pts)]
		if a.Dist(b) < 1e-8 {
			continue
		}
		segs = append(segs, geom.LineSeg(a, b))
	}
	return segs
}

// Writer builds an ASCII DXF in millimetres ($INSUNITS = 4).
type Writer struct {
	b strings.Builder
}

func NewWriter() *Writer {
	w := &Writer{}
	w.pair(0, "SECTION")
	w.pair(2, "HEADER")
	w.pair(9, "$INSUNITS")
	w.pair(70, "4")
	w.pair(9, "$MEASUREMENT")
	w.pair(70, "1")
	w.pair(0, "ENDSEC")
	w.pair(0, "SECTION")
	w.pair(2, "ENTITIES")
	return w
}

func (w *Writer) pair(code int, val string) {
	fmt.Fprintf(&w.b, "%d\n%s\n", code, val)
}

func (w *Writer) f(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}

// Line emits a LINE entity.
func (w *Writer) Line(layer string, x1, y1, x2, y2 float64) {
	w.pair(0, "LINE")
	w.pair(8, layer)
	w.pair(10, w.f(x1))
	w.pair(20, w.f(y1))
	w.pair(11, w.f(x2))
	w.pair(21, w.f(y2))
}

// Circle emits a CIRCLE entity.
func (w *Writer) Circle(layer string, cx, cy, r float64) {
	w.pair(0, "CIRCLE")
	w.pair(8, layer)
	w.pair(10, w.f(cx))
	w.pair(20, w.f(cy))
	w.pair(40, w.f(r))
}

// Arc emits a counter-clockwise ARC. Angles are degrees.
func (w *Writer) Arc(layer string, cx, cy, r, a0, a1 float64) {
	w.pair(0, "ARC")
	w.pair(8, layer)
	w.pair(10, w.f(cx))
	w.pair(20, w.f(cy))
	w.pair(40, w.f(r))
	w.pair(50, w.f(a0))
	w.pair(51, w.f(a1))
}

// LWPoly emits an LWPOLYLINE. Bulge is tan(sweep/4) on the vertex that starts the arc.
func (w *Writer) LWPoly(layer string, closed bool, verts []Vertex) {
	w.pair(0, "LWPOLYLINE")
	w.pair(8, layer)
	w.pair(90, strconv.Itoa(len(verts)))
	flag := 0
	if closed {
		flag = 1
	}
	w.pair(70, strconv.Itoa(flag))
	for _, v := range verts {
		w.pair(10, w.f(v.X))
		w.pair(20, w.f(v.Y))
		if math.Abs(v.Bulge) > 1e-12 {
			w.pair(42, w.f(v.Bulge))
		}
	}
}

// Rect emits a closed rectangular LWPOLYLINE.
func (w *Writer) Rect(layer string, x, y, width, height float64) {
	w.LWPoly(layer, true, []Vertex{
		{X: x, Y: y},
		{X: x + width, Y: y},
		{X: x + width, Y: y + height},
		{X: x, Y: y + height},
	})
}

// Bytes finishes the document.
func (w *Writer) Bytes() []byte {
	w.pair(0, "ENDSEC")
	w.pair(0, "EOF")
	return []byte(w.b.String())
}
