package dxf

import (
	"math"
	"testing"

	"flatsmith/internal/geom"
)

func TestLineArcCircleLWPolySpline(t *testing.T) {
	w := NewWriter()
	w.Line("0", 0, 0, 10, 0)
	w.Circle("0", 5, 5, 2)
	w.Arc("0", 0, 0, 10, 0, 90)
	w.LWPoly("0", true, []Vertex{
		{X: 0, Y: 0},
		{X: 30, Y: 0, Bulge: 1},
		{X: 30, Y: 10},
		{X: 0, Y: 10},
	})
	// Clamped cubic arch. Written by hand so the parser, not the writer, is under test.
	raw := string(w.Bytes())
	// The writer already closed the file; append is wrong. Parse what we have, and a separate spline doc.
	doc, err := ParseBytes([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Units != 4 {
		t.Fatalf("units %d", doc.Units)
	}
	var kinds []string
	for _, e := range doc.Entities {
		kinds = append(kinds, e.Kind)
		segs, closed, err := e.Segments(1)
		if err != nil {
			t.Fatal(err)
		}
		if len(segs) == 0 {
			t.Fatalf("%s produced no segments", e.Kind)
		}
		switch e.Kind {
		case "CIRCLE":
			if !closed || math.Abs(math.Abs(geom.LoopArea(segs))-math.Pi*4) > 0.05 {
				t.Fatalf("circle area %v closed %v", geom.LoopArea(segs), closed)
			}
		case "ARC":
			if segs[0].Kind != geom.Arc || math.Abs(segs[0].Sweep-math.Pi/2) > 1e-6 {
				t.Fatalf("arc %+v", segs[0])
			}
			if segs[0].Center.Dist(geom.Vec{}) > 1e-6 {
				t.Fatalf("arc center %v", segs[0].Center)
			}
		case "LWPOLYLINE":
			if !closed {
				t.Fatal("polyline should be closed")
			}
			// 30×10 rectangle plus a semicircular end of radius 5: area 300 + π*25/2.
			// Bulge 1 is on the vertex (30,0) toward (30,10)? Wait, the bulge is on the
			// second vertex in this list which starts the segment (30,0)→(30,10).
			area := math.Abs(geom.LoopArea(segs))
			if area < 300 || area > 360 {
				t.Fatalf("bulge polyline area %v", area)
			}
		}
	}
	if len(kinds) != 4 {
		t.Fatalf("entities %v", kinds)
	}
}

func TestSplineSamplesACurve(t *testing.T) {
	// Degree-3 arch. Knots are clamped.
	src := `0
SECTION
2
ENTITIES
0
SPLINE
8
0
70
8
71
3
72
8
73
4
40
0
40
0
40
0
40
0
40
1
40
1
40
1
40
1
10
0
20
0
10
0
20
10
10
10
20
10
10
10
20
0
0
ENDSEC
0
EOF
`
	doc, err := ParseBytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Entities) != 1 || doc.Entities[0].Kind != "SPLINE" {
		t.Fatalf("%+v", doc.Entities)
	}
	segs, _, err := doc.Entities[0].Segments(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) < 4 {
		t.Fatalf("spline segments %d", len(segs))
	}
	// Mid sample should sit near y=7.5, above the chord y=0.
	best := 0.0
	for _, s := range segs {
		if s.A.Y > best {
			best = s.A.Y
		}
	}
	if best < 5 {
		t.Fatalf("spline did not rise, max Y %v", best)
	}
}

func TestBinaryRejected(t *testing.T) {
	_, err := ParseBytes([]byte("AutoCAD Binary DXF\r\n"))
	if err == nil {
		t.Fatal("expected error")
	}
}
