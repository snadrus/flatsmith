// Package svg reads flat-pattern SVG (path, rect, circle, ellipse, polygon,
// polyline, line) into line and arc segments, scaled to millimetres.
package svg

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"

	"flatsmith/internal/geom"
)

// Subpath is one SVG subpath after transforms, in millimetres.
type Subpath struct {
	Segs   []geom.Seg
	Closed bool
}

// ParseBytes reads an SVG document into subpaths.
func ParseBytes(b []byte) ([]Subpath, []string, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) { return input, nil }
	var warnings []string
	var subs []Subpath
	var stack []xform
	cur := ident()
	defs := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, warnings, fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			attrs := attrMap(t.Attr)
			if name == "defs" || name == "clippath" || name == "symbol" || name == "marker" || name == "pattern" || name == "mask" {
				defs++
			}
			local := parseTransform(attrs["transform"])
			next := cur.Mul(local)
			switch name {
			case "svg":
				stack = append(stack, cur)
				cur = next.Mul(viewBoxXform(attrs, &warnings))
			case "g":
				stack = append(stack, cur)
				cur = next
			default:
				if defs > 0 {
					break
				}
				got, w := geometry(name, attrs, next)
				warnings = append(warnings, w...)
				subs = append(subs, got...)
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == "defs" || name == "clippath" || name == "symbol" || name == "marker" || name == "pattern" || name == "mask" {
				if defs > 0 {
					defs--
				}
			}
			if name == "svg" || name == "g" {
				if len(stack) > 0 {
					cur = stack[len(stack)-1]
					stack = stack[:len(stack)-1]
				}
			}
		}
	}
	if len(subs) == 0 {
		return nil, warnings, fmt.Errorf("svg: no geometry")
	}
	return subs, warnings, nil
}

func attrMap(attrs []xml.Attr) map[string]string {
	m := make(map[string]string, len(attrs))
	for _, a := range attrs {
		m[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
	}
	return m
}

func geometry(name string, attrs map[string]string, xf xform) ([]Subpath, []string) {
	switch name {
	case "path":
		return pathData(attrs["d"], xf)
	case "rect":
		x := num(attrs["x"])
		y := num(attrs["y"])
		w := num(attrs["width"])
		h := num(attrs["height"])
		if w <= 0 || h <= 0 {
			return nil, nil
		}
		segs := []geom.Seg{
			geom.LineSeg(geom.Vec{x, y}, geom.Vec{x + w, y}),
			geom.LineSeg(geom.Vec{x + w, y}, geom.Vec{x + w, y + h}),
			geom.LineSeg(geom.Vec{x + w, y + h}, geom.Vec{x, y + h}),
			geom.LineSeg(geom.Vec{x, y + h}, geom.Vec{x, y}),
		}
		return []Subpath{{Segs: xf.applyPath(segs), Closed: true}}, nil
	case "circle":
		c := geom.Vec{num(attrs["cx"]), num(attrs["cy"])}
		r := num(attrs["r"])
		if r <= 0 {
			return nil, nil
		}
		return []Subpath{{Segs: xf.applyPath([]geom.Seg{geom.CircleSeg(c, r)}), Closed: true}}, nil
	case "ellipse":
		c := geom.Vec{num(attrs["cx"]), num(attrs["cy"])}
		rx, ry := num(attrs["rx"]), num(attrs["ry"])
		if rx <= 0 || ry <= 0 {
			return nil, nil
		}
		if math.Abs(rx-ry) <= 1e-6 {
			return []Subpath{{Segs: xf.applyPath([]geom.Seg{geom.CircleSeg(c, rx)}), Closed: true}}, nil
		}
		segs := ellipseSegs(c, rx, ry, 48)
		return []Subpath{{Segs: xf.applyPath(segs), Closed: true}}, nil
	case "line":
		a := geom.Vec{num(attrs["x1"]), num(attrs["y1"])}
		b := geom.Vec{num(attrs["x2"]), num(attrs["y2"])}
		return []Subpath{{Segs: xf.applyPath([]geom.Seg{geom.LineSeg(a, b)})}}, nil
	case "polygon":
		pts := parsePoints(attrs["points"])
		return polySub(pts, true, xf), nil
	case "polyline":
		pts := parsePoints(attrs["points"])
		return polySub(pts, false, xf), nil
	default:
		return nil, nil
	}
}

func polySub(pts []geom.Vec, closed bool, xf xform) []Subpath {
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
		if a.Dist(b) < 1e-9 {
			continue
		}
		segs = append(segs, geom.LineSeg(a, b))
	}
	if len(segs) == 0 {
		return nil
	}
	return []Subpath{{Segs: xf.applyPath(segs), Closed: closed}}
}

func ellipseSegs(c geom.Vec, rx, ry float64, n int) []geom.Seg {
	var segs []geom.Seg
	prev := geom.Vec{c.X + rx, c.Y}
	for i := 1; i <= n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		p := geom.Vec{c.X + rx*math.Cos(a), c.Y + ry*math.Sin(a)}
		segs = append(segs, geom.LineSeg(prev, p))
		prev = p
	}
	return segs
}

func pathData(d string, xf xform) ([]Subpath, []string) {
	var warnings []string
	var subs []Subpath
	var curSub []geom.Seg
	var start, cur geom.Vec
	var cmd byte
	var lastCubic, lastQuad geom.Vec
	var haveCubic, haveQuad bool
	flush := func(closed bool) {
		if len(curSub) == 0 {
			return
		}
		subs = append(subs, Subpath{Segs: xf.applyPath(curSub), Closed: closed})
		curSub = nil
	}
	i := 0
	for i < len(d) {
		i = skipSep(d, i)
		if i >= len(d) {
			break
		}
		if isCmd(d[i]) {
			cmd = d[i]
			i++
		} else if cmd == 0 {
			warnings = append(warnings, "svg: path data does not start with a command")
			break
		}
		rel := cmd >= 'a' && cmd <= 'z'
		switch cmd {
		case 'Z', 'z':
			if cur.Dist(start) > 1e-9 {
				curSub = append(curSub, geom.LineSeg(cur, start))
			}
			flush(true)
			cur = start
			haveCubic, haveQuad = false, false
		case 'M', 'm':
			flush(false)
			x, y, ni, ok := readPair(d, i)
			if !ok {
				warnings = append(warnings, "svg: moveto missing coordinates")
				i = len(d)
				break
			}
			i = ni
			if rel {
				x, y = cur.X+x, cur.Y+y
			}
			cur = geom.Vec{x, y}
			start = cur
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			haveCubic, haveQuad = false, false
		case 'L', 'l':
			x, y, ni, ok := readPair(d, i)
			if !ok {
				break
			}
			i = ni
			p := absPoint(cur, x, y, rel)
			curSub = append(curSub, geom.LineSeg(cur, p))
			cur = p
			haveCubic, haveQuad = false, false
		case 'H', 'h':
			x, ni, ok := readNum(d, i)
			if !ok {
				break
			}
			i = ni
			if rel {
				x = cur.X + x
			}
			p := geom.Vec{x, cur.Y}
			curSub = append(curSub, geom.LineSeg(cur, p))
			cur = p
			haveCubic, haveQuad = false, false
		case 'V', 'v':
			y, ni, ok := readNum(d, i)
			if !ok {
				break
			}
			i = ni
			if rel {
				y = cur.Y + y
			}
			p := geom.Vec{cur.X, y}
			curSub = append(curSub, geom.LineSeg(cur, p))
			cur = p
			haveCubic, haveQuad = false, false
		case 'C', 'c':
			nums, ni, ok := readN(d, i, 6)
			if !ok {
				break
			}
			i = ni
			p1 := absPoint(cur, nums[0], nums[1], rel)
			p2 := absPoint(cur, nums[2], nums[3], rel)
			p3 := absPoint(cur, nums[4], nums[5], rel)
			curSub = append(curSub, cubicSegs(cur, p1, p2, p3, 8)...)
			lastCubic = p2
			haveCubic = true
			haveQuad = false
			cur = p3
		case 'S', 's':
			nums, ni, ok := readN(d, i, 4)
			if !ok {
				break
			}
			i = ni
			c1 := cur
			if haveCubic {
				c1 = geom.Vec{2*cur.X - lastCubic.X, 2*cur.Y - lastCubic.Y}
			}
			p2 := absPoint(cur, nums[0], nums[1], rel)
			p3 := absPoint(cur, nums[2], nums[3], rel)
			curSub = append(curSub, cubicSegs(cur, c1, p2, p3, 8)...)
			lastCubic = p2
			haveCubic = true
			haveQuad = false
			cur = p3
		case 'Q', 'q':
			nums, ni, ok := readN(d, i, 4)
			if !ok {
				break
			}
			i = ni
			c1 := absPoint(cur, nums[0], nums[1], rel)
			p2 := absPoint(cur, nums[2], nums[3], rel)
			curSub = append(curSub, quadSegs(cur, c1, p2, 8)...)
			lastQuad = c1
			haveQuad = true
			haveCubic = false
			cur = p2
		case 'T', 't':
			x, y, ni, ok := readPair(d, i)
			if !ok {
				break
			}
			i = ni
			c1 := cur
			if haveQuad {
				c1 = geom.Vec{2*cur.X - lastQuad.X, 2*cur.Y - lastQuad.Y}
			}
			p2 := absPoint(cur, x, y, rel)
			curSub = append(curSub, quadSegs(cur, c1, p2, 8)...)
			lastQuad = c1
			haveQuad = true
			haveCubic = false
			cur = p2
		case 'A', 'a':
			nums, ni, ok := readN(d, i, 7)
			if !ok {
				break
			}
			i = ni
			end := absPoint(cur, nums[5], nums[6], rel)
			arc := svgArc(cur, end, nums[0], nums[1], nums[2], nums[3] != 0, nums[4] != 0)
			curSub = append(curSub, arc...)
			cur = end
			haveCubic, haveQuad = false, false
		default:
			warnings = append(warnings, fmt.Sprintf("svg: unsupported path command %q", string(cmd)))
			cmd = 0
		}
	}
	flush(false)
	return subs, warnings
}

func absPoint(cur geom.Vec, x, y float64, rel bool) geom.Vec {
	if rel {
		return geom.Vec{cur.X + x, cur.Y + y}
	}
	return geom.Vec{x, y}
}

func cubicSegs(p0, p1, p2, p3 geom.Vec, n int) []geom.Seg {
	var segs []geom.Seg
	prev := p0
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		p := p0.Mul(u * u * u).Add(p1.Mul(3 * u * u * t)).Add(p2.Mul(3 * u * t * t)).Add(p3.Mul(t * t * t))
		segs = append(segs, geom.LineSeg(prev, p))
		prev = p
	}
	return segs
}

func quadSegs(p0, p1, p2 geom.Vec, n int) []geom.Seg {
	var segs []geom.Seg
	prev := p0
	for i := 1; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		p := p0.Mul(u * u).Add(p1.Mul(2 * u * t)).Add(p2.Mul(t * t))
		segs = append(segs, geom.LineSeg(prev, p))
		prev = p
	}
	return segs
}

func svgArc(p1, p2 geom.Vec, rx, ry, phiDeg float64, large, sweep bool) []geom.Seg {
	if p1.Dist(p2) < 1e-9 {
		return nil
	}
	if math.Abs(rx) < 1e-12 || math.Abs(ry) < 1e-12 {
		return []geom.Seg{geom.LineSeg(p1, p2)}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := phiDeg * math.Pi / 180
	cosφ, sinφ := math.Cos(phi), math.Sin(phi)
	dx := (p1.X - p2.X) / 2
	dy := (p1.Y - p2.Y) / 2
	x1p := cosφ*dx + sinφ*dy
	y1p := -sinφ*dx + cosφ*dy
	lam := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den > 1e-18 && num > 0 {
		coef = math.Sqrt(num / den)
	}
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := coef * -ry * x1p / rx
	cx := cosφ*cxp - sinφ*cyp + (p1.X+p2.X)/2
	cy := sinφ*cxp + cosφ*cyp + (p1.Y+p2.Y)/2
	start := angleBetween(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	delta := angleBetween((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	} else if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	if math.Abs(rx-ry) <= 1e-3*math.Max(1, rx) && math.Abs(math.Mod(phi, math.Pi)) < 1e-3 {
		return []geom.Seg{{
			Kind: geom.Arc, A: p1, B: p2, Center: geom.Vec{cx, cy}, Radius: (rx + ry) / 2,
			Sweep: delta, CW: delta < 0,
		}}
	}
	n := int(math.Ceil(math.Abs(delta) / (math.Pi / 18)))
	if n < 2 {
		n = 2
	}
	if n > 72 {
		n = 72
	}
	var segs []geom.Seg
	prev := p1
	for i := 1; i <= n; i++ {
		th := start + delta*float64(i)/float64(n)
		ex := rx * math.Cos(th)
		ey := ry * math.Sin(th)
		p := geom.Vec{cosφ*ex - sinφ*ey + cx, sinφ*ex + cosφ*ey + cy}
		segs = append(segs, geom.LineSeg(prev, p))
		prev = p
	}
	if len(segs) > 0 {
		segs[len(segs)-1].B = p2
	}
	return segs
}

func angleBetween(ux, uy, vx, vy float64) float64 {
	return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
}

func isCmd(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func skipSep(s string, i int) int {
	for i < len(s) {
		if s[i] == ',' || unicode.IsSpace(rune(s[i])) {
			i++
			continue
		}
		break
	}
	return i
}

func readPair(s string, i int) (float64, float64, int, bool) {
	x, i, ok := readNum(s, i)
	if !ok {
		return 0, 0, i, false
	}
	y, i, ok := readNum(s, i)
	if !ok {
		return 0, 0, i, false
	}
	return x, y, i, true
}

func readN(s string, i, n int) ([]float64, int, bool) {
	out := make([]float64, n)
	for k := 0; k < n; k++ {
		v, ni, ok := readNum(s, i)
		if !ok {
			return nil, i, false
		}
		out[k] = v
		i = ni
	}
	return out, i, true
}

func readNum(s string, i int) (float64, int, bool) {
	i = skipSep(s, i)
	if i >= len(s) {
		return 0, i, false
	}
	start := i
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	saw := false
	dot := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			saw = true
			i++
			continue
		}
		if c == '.' && !dot {
			dot = true
			i++
			continue
		}
		break
	}
	if !saw {
		return 0, start, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > k {
			i = j
		}
	}
	v, err := strconv.ParseFloat(s[start:i], 64)
	if err != nil {
		return 0, start, false
	}
	return v, i, true
}

func num(s string) float64 {
	v, _, _ := readNum(s, 0)
	return v
}

func parsePoints(s string) []geom.Vec {
	var pts []geom.Vec
	i := 0
	for {
		x, y, ni, ok := readPair(s, i)
		if !ok {
			break
		}
		pts = append(pts, geom.Vec{x, y})
		i = ni
	}
	return pts
}

// ---- transforms and units ----

type xform struct {
	a, b, c, d, e, f float64
}

func ident() xform { return xform{1, 0, 0, 1, 0, 0} }

func (m xform) Mul(n xform) xform {
	// m * n, n applied first.
	return xform{
		m.a*n.a + m.c*n.b,
		m.b*n.a + m.d*n.b,
		m.a*n.c + m.c*n.d,
		m.b*n.c + m.d*n.d,
		m.a*n.e + m.c*n.f + m.e,
		m.b*n.e + m.d*n.f + m.f,
	}
}

func (m xform) apply(p geom.Vec) geom.Vec {
	return geom.Vec{m.a*p.X + m.c*p.Y + m.e, m.b*p.X + m.d*p.Y + m.f}
}

func (m xform) det() float64 { return m.a*m.d - m.b*m.c }

func (m xform) uniform() (float64, bool) {
	c1 := math.Hypot(m.a, m.b)
	c2 := math.Hypot(m.c, m.d)
	if c1 < 1e-15 || c2 < 1e-15 {
		return 1, false
	}
	if math.Abs(c1-c2) > 1e-3*math.Max(c1, 1) {
		return c1, false
	}
	dot := m.a*m.c + m.b*m.d
	if math.Abs(dot) > 1e-3*c1*c1 {
		return c1, false
	}
	return c1, true
}

func (m xform) applyPath(segs []geom.Seg) []geom.Seg {
	if len(segs) == 0 {
		return nil
	}
	if _, ok := m.uniform(); !ok {
		var out []geom.Seg
		for _, s := range segs {
			pts := s.Tessellate(0.15)
			pts = append(pts, s.B)
			for i := 0; i < len(pts)-1; i++ {
				a := m.apply(pts[i])
				b := m.apply(pts[i+1])
				if a.Dist(b) < 1e-9 {
					continue
				}
				out = append(out, geom.LineSeg(a, b))
			}
		}
		return out
	}
	out := make([]geom.Seg, 0, len(segs))
	for _, s := range segs {
		out = append(out, m.applySeg(s))
	}
	return out
}

func (m xform) applySeg(s geom.Seg) geom.Seg {
	s.A = m.apply(s.A)
	s.B = m.apply(s.B)
	if s.Kind != geom.Arc {
		return s
	}
	s.Center = m.apply(s.Center)
	if m.det() < 0 {
		s.Sweep = -s.Sweep
		s.CW = !s.CW
	}
	s.Radius = s.A.Dist(s.Center)
	return s
}

func translate(x, y float64) xform { return xform{1, 0, 0, 1, x, y} }
func scale(x, y float64) xform     { return xform{x, 0, 0, y, 0, 0} }
func rotate(deg, cx, cy float64) xform {
	r := deg * math.Pi / 180
	s, c := math.Sincos(r)
	// T(c) * R * T(-c)
	return translate(cx, cy).Mul(xform{c, s, -s, c, 0, 0}).Mul(translate(-cx, -cy))
}

func parseTransform(s string) xform {
	m := ident()
	i := 0
	for i < len(s) {
		i = skipSep(s, i)
		if i >= len(s) {
			break
		}
		j := i
		for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
			j++
		}
		name := strings.ToLower(s[i:j])
		i = skipSep(s, j)
		if i >= len(s) || s[i] != '(' {
			break
		}
		i++
		end := strings.IndexByte(s[i:], ')')
		if end < 0 {
			break
		}
		body := s[i : i+end]
		i += end + 1
		nums := parsePoints(strings.ReplaceAll(body, ",", " "))
		// parsePoints pairs numbers. Transforms may have odd counts. Use raw scanner.
		vals := allNums(body)
		var op xform
		switch name {
		case "translate":
			tx, ty := 0.0, 0.0
			if len(vals) > 0 {
				tx = vals[0]
			}
			if len(vals) > 1 {
				ty = vals[1]
			}
			op = translate(tx, ty)
		case "scale":
			sx, sy := 1.0, 1.0
			if len(vals) > 0 {
				sx = vals[0]
				sy = sx
			}
			if len(vals) > 1 {
				sy = vals[1]
			}
			op = scale(sx, sy)
		case "rotate":
			ang, cx, cy := 0.0, 0.0, 0.0
			if len(vals) > 0 {
				ang = vals[0]
			}
			if len(vals) > 2 {
				cx, cy = vals[1], vals[2]
			}
			op = rotate(ang, cx, cy)
		case "matrix":
			if len(vals) >= 6 {
				op = xform{vals[0], vals[1], vals[2], vals[3], vals[4], vals[5]}
			} else {
				op = ident()
			}
		default:
			op = ident()
		}
		_ = nums
		m = m.Mul(op)
	}
	return m
}

func allNums(s string) []float64 {
	var out []float64
	i := 0
	for i < len(s) {
		v, ni, ok := readNum(s, i)
		if !ok {
			if ni == i {
				i++
			} else {
				i = ni
			}
			continue
		}
		out = append(out, v)
		i = ni
	}
	return out
}

func viewBoxXform(attrs map[string]string, warnings *[]string) xform {
	vb := allNums(attrs["viewbox"])
	minx, miny, vw, vh := 0.0, 0.0, 0.0, 0.0
	if len(vb) >= 4 {
		minx, miny, vw, vh = vb[0], vb[1], vb[2], vb[3]
	}
	ww, wu := lengthMM(attrs["width"])
	hh, hu := lengthMM(attrs["height"])
	sx, sy := 1.0, 1.0
	if vw > 0 && ww > 0 {
		sx = ww / vw
	}
	if vh > 0 && hh > 0 {
		sy = hh / vh
	}
	if ww == 0 && hh > 0 && vw > 0 {
		sx = sy
	}
	if hh == 0 && ww > 0 && vh > 0 {
		sy = sx
	}
	if wu == "" && hu == "" && ww == 0 && hh == 0 {
		*warnings = append(*warnings, "svg: unitless coordinates assumed to be millimetres")
	}
	return scale(sx, sy).Mul(translate(-minx, -miny))
}

// lengthMM parses an SVG length into millimetres. Unitless values are returned
// as-is (caller treats them as user units). The unit tag is "", "mm", or "px".
func lengthMM(s string) (float64, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, ""
	}
	i := 0
	v, ni, ok := readNum(s, 0)
	if !ok {
		return 0, ""
	}
	i = ni
	unit := strings.ToLower(strings.TrimSpace(s[i:]))
	switch unit {
	case "", "px":
		return v, unit
	case "mm":
		return v, "mm"
	case "cm":
		return v * 10, "mm"
	case "in":
		return v * 25.4, "mm"
	case "pt":
		return v * 25.4 / 72, "mm"
	case "pc":
		return v * 25.4 / 6, "mm"
	case "m":
		return v * 1000, "mm"
	default:
		return v, unit
	}
}
