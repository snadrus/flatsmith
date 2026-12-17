// Package model turns DXF and SVG flat patterns into healed contours in millimetres.
package model

import (
	"fmt"

	"flatsmith/internal/dxf"
	"flatsmith/internal/geom"
	"flatsmith/internal/heal"
	"flatsmith/internal/svg"
)

// Part is one rigid flat pattern.
type Part struct {
	Name     string         `json:"name"`
	Contours []geom.Contour `json:"-"`
	Area     float64        `json:"area"`
	BBox     geom.Box       `json:"bbox"`
	Warnings []string       `json:"warnings,omitempty"`
	Source   string         `json:"source,omitempty"`
	UnitName string         `json:"unit,omitempty"`
}

// Shape tessellates every contour for nesting and collision tests.
func (p Part) Shape(tol float64) geom.Shape {
	if tol <= 0 {
		tol = 0.35
	}
	sh := geom.Shape{Bodies: make([]geom.Body, 0, len(p.Contours))}
	for _, c := range p.Contours {
		body := c.BodyPoly(tol)
		if len(body.Outer) >= 3 {
			sh.Bodies = append(sh.Bodies, body)
		}
	}
	return sh
}

// FromDXF parses an ASCII DXF flat pattern.
func FromDXF(name string, data []byte) (Part, error) {
	doc, err := dxf.ParseBytes(data)
	if err != nil {
		return Part{}, err
	}
	scale, unit, assumed := dxf.ScaleToMM(doc.Units)
	var warnings []string
	if assumed {
		if doc.Units == 0 {
			warnings = append(warnings, "dxf: $INSUNITS missing; coordinates assumed to be millimetres")
		} else {
			warnings = append(warnings, fmt.Sprintf("dxf: unsupported $INSUNITS %d; assumed millimetres", doc.Units))
		}
	}
	var closed [][]geom.Seg
	var open []geom.Seg
	for _, e := range doc.Entities {
		segs, isClosed, err := e.Segments(scale)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		if len(segs) == 0 {
			continue
		}
		if isClosed {
			closed = append(closed, segs)
		} else {
			open = append(open, segs...)
		}
	}
	return finish(name, "dxf", unit, closed, open, warnings)
}

// FromSVG parses an SVG flat pattern.
func FromSVG(name string, data []byte) (Part, error) {
	subs, warnings, err := svg.ParseBytes(data)
	if err != nil {
		return Part{}, err
	}
	var closed [][]geom.Seg
	var open []geom.Seg
	for _, s := range subs {
		if len(s.Segs) == 0 {
			continue
		}
		if s.Closed {
			closed = append(closed, s.Segs)
		} else {
			open = append(open, s.Segs...)
		}
	}
	return finish(name, "svg", "mm", closed, open, warnings)
}

func finish(name, source, unit string, closed [][]geom.Seg, open []geom.Seg, warnings []string) (Part, error) {
	contours, more := heal.Build(closed, open, heal.DefaultOptions())
	warnings = append(warnings, more...)
	if len(contours) == 0 {
		return Part{}, fmt.Errorf("%s: no closed contours in %s", source, name)
	}
	p := Part{
		Name: name, Contours: contours, Warnings: warnings,
		Source: source, UnitName: unit,
	}
	box := geom.EmptyBox()
	var area float64
	for _, c := range p.Contours {
		area += c.Area()
		for _, pt := range c.BodyPoly(0.4).Outer {
			box.Include(pt)
		}
	}
	p.Area = area
	p.BBox = box
	return p, nil
}
