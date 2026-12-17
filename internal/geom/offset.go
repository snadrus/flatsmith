package geom

import "math"

// OffsetLoop shifts a closed loop to the right of travel by dist millimetres.
// Outers must be counter-clockwise and holes clockwise so the shift moves into
// the waste (kerf compensation). Line-line corners are mitred; other joints are bevelled.
// Dist <= 0 returns the loop unchanged.
func OffsetLoop(segs []Seg, dist float64) ([]Seg, bool) {
	if dist <= 1e-9 || len(segs) == 0 {
		return append([]Seg(nil), segs...), true
	}
	off := make([]Seg, len(segs))
	for i, s := range segs {
		ns, ok := offsetSeg(s, dist)
		if !ok {
			return nil, false
		}
		off[i] = ns
	}
	out := make([]Seg, 0, len(segs)+4)
	for i := range off {
		j := (i + 1) % len(off)
		a, b := off[i], off[j]
		if a.Kind == Line && b.Kind == Line {
			if p, ok := LineIntersect(a.A, a.B, b.A, b.B); ok {
				// Reject enormous mitres (nearly parallel edges, concave spikes).
				if p.Dist(a.B) < math.Max(dist*4, 2) && p.Dist(b.A) < math.Max(dist*4, 2) {
					a.B = p
					b.A = p
					off[i], off[j] = a, b
					continue
				}
			}
		}
		// Bevel: keep both endpoints and bridge them.
		if a.B.Dist(b.A) > 1e-6 {
			off[i] = a
			// bridge inserted after we rebuild
		}
	}
	for i := range off {
		j := (i + 1) % len(off)
		out = append(out, off[i])
		if off[i].B.Dist(off[j].A) > 1e-4 {
			out = append(out, LineSeg(off[i].B, off[j].A))
		}
	}
	// Drop tiny segments produced by the joins.
	clean := out[:0]
	for _, s := range out {
		if s.Length() > 1e-4 {
			clean = append(clean, s)
		}
	}
	if len(clean) < 3 && len(segs) >= 3 {
		return nil, false
	}
	return clean, true
}

func offsetSeg(s Seg, dist float64) (Seg, bool) {
	if s.Kind == Line || s.Radius < 1e-12 {
		d := s.B.Sub(s.A)
		if d.Len() < 1e-12 {
			return s, false
		}
		n := d.Right().Unit().Mul(dist)
		return LineSeg(s.A.Add(n), s.B.Add(n)), true
	}
	sign := 1.0
	if s.Sweep < 0 {
		sign = -1
	}
	r := s.Radius + dist*sign
	if r <= 0.05 {
		return Seg{}, false
	}
	// Waste normal for CCW is outward (+radial); radius grows.
	// For CW it is inward; radius shrinks. Rebuild endpoints from the new radius.
	a0 := math.Atan2(s.A.Y-s.Center.Y, s.A.X-s.Center.X)
	a1 := a0 + s.Sweep
	out := s
	out.Radius = r
	out.A = Vec{s.Center.X + r*math.Cos(a0), s.Center.Y + r*math.Sin(a0)}
	out.B = Vec{s.Center.X + r*math.Cos(a1), s.Center.Y + r*math.Sin(a1)}
	return out, true
}
