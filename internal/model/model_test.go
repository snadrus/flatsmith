package model

import (
	"math"
	"testing"
)

func TestInchesAndOldPolyline(t *testing.T) {
	src := `0
SECTION
2
HEADER
9
$INSUNITS
70
1
0
ENDSEC
0
SECTION
2
ENTITIES
0
POLYLINE
8
0
66
1
70
1
10
0
20
0
0
VERTEX
8
0
10
0
20
0
0
VERTEX
8
0
10
1
20
0
0
VERTEX
8
0
10
1
20
1
0
VERTEX
8
0
10
0
20
1
0
SEQEND
0
ENDSEC
0
EOF
`
	p, err := FromDXF("inch-square", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := 25.4 * 25.4
	if math.Abs(p.Area-want) > 0.1 {
		t.Fatalf("area %v want %v", p.Area, want)
	}
	if p.UnitName != "in" {
		t.Fatalf("unit %s", p.UnitName)
	}
}

func TestSVGRectWithHoleAndInches(t *testing.T) {
	src := `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="80mm" viewBox="0 0 100 80">
  <rect x="0" y="0" width="100" height="80"/>
  <circle cx="40" cy="40" r="10"/>
</svg>`
	p, err := FromSVG("panel", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := 8000 - math.Pi*100
	if math.Abs(p.Area-want) > 2 {
		t.Fatalf("area %v want %v warnings %v", p.Area, want, p.Warnings)
	}
	holes := 0
	for _, c := range p.Contours {
		holes += len(c.Holes)
	}
	if holes != 1 {
		t.Fatalf("want one hole, got %d contours", holes)
	}

	inch := `<svg width="2in" height="1in" viewBox="0 0 2 1">
	  <g transform="translate(0.5 0.25)">
	    <rect x="0" y="0" width="1" height="0.5"/>
	  </g>
	</svg>`
	p, err = FromSVG("inch", []byte(inch))
	if err != nil {
		t.Fatal(err)
	}
	want = 25.4 * 12.7
	if math.Abs(p.Area-want) > 0.5 {
		t.Fatalf("inch area %v want %v bbox %+v", p.Area, want, p.BBox)
	}
}
