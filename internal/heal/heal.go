// Package heal stitches loose DXF/SVG segments into closed contours and
// classifies holes by containment.
package heal

import (
	"fmt"
	"math"

	"flatsmith/internal/geom"
)

// Options controls endpoint snapping and the gap that may still be bridged.
type Options struct {
	Snap    float64 // cluster endpoints closer than this (mm)
	Bridge  float64 // close an open chain when its ends are at most this far apart
	MinArea float64
}

func DefaultOptions() Options {
	return Options{Snap: 0.05, Bridge: 0.5, MinArea: 0.5}
}

type node struct {
	p geom.Vec
}

type edge struct {
	a, b int
	seg  geom.Seg
	used bool
}

// Build joins open segments, keeps already-closed loops, and returns contours
// whose outers are counter-clockwise and whose holes are clockwise.
func Build(closed [][]geom.Seg, open []geom.Seg, opt Options) ([]geom.Contour, []string) {
	if opt.Snap <= 0 {
		opt.Snap = 0.05
	}
	if opt.Bridge <= 0 {
		opt.Bridge = opt.Snap
	}
	if opt.MinArea <= 0 {
		opt.MinArea = 0.5
	}
	var warnings []string
	loops := make([][]geom.Seg, 0, len(closed)+4)
	for _, lp := range closed {
		if len(lp) == 0 {
			continue
		}
		loops = append(loops, lp)
	}
	chains, bridged := trace(open, opt)
	warnings = append(warnings, bridged...)
	loops = append(loops, chains...)

	type item struct {
		segs   []geom.Seg
		poly   []geom.Vec
		area   float64
		parent int
		depth  int
	}
	items := make([]item, 0, len(loops))
	for _, lp := range loops {
		area := geom.LoopArea(lp)
		if math.Abs(area) < opt.MinArea {
			continue
		}
		poly := geom.Dedup(geom.TessellateLoop(lp, 0.2), 1e-6)
		if len(poly) < 3 {
			continue
		}
		items = append(items, item{segs: lp, poly: poly, area: area, parent: -1})
	}
	// Smallest containing loop is the parent.
	for i := range items {
		probe := interiorPoint(items[i].poly)
		best := -1
		bestAbs := math.Inf(1)
		for j := range items {
			if i == j {
				continue
			}
			if math.Abs(items[j].area) <= math.Abs(items[i].area)+1e-6 {
				continue
			}
			if geom.RayCast(items[j].poly, probe) && math.Abs(items[j].area) < bestAbs {
				best = j
				bestAbs = math.Abs(items[j].area)
			}
		}
		items[i].parent = best
	}
	for i := range items {
		d := 0
		p := items[i].parent
		seen := map[int]bool{}
		for p >= 0 && !seen[p] {
			seen[p] = true
			d++
			p = items[p].parent
		}
		items[i].depth = d
	}

	indexOf := map[int]int{}
	var contours []geom.Contour
	for i, it := range items {
		if it.depth%2 == 0 {
			indexOf[i] = len(contours)
			contours = append(contours, geom.Contour{Outer: geom.EnsureCCW(it.segs)})
		}
	}
	for _, it := range items {
		if it.depth%2 != 1 {
			continue
		}
		p := it.parent
		guard := 0
		for p >= 0 && items[p].depth%2 != 0 && guard < 32 {
			p = items[p].parent
			guard++
		}
		if p < 0 {
			warnings = append(warnings, "heal: dropped a hole with no outer contour")
			continue
		}
		ci := indexOf[p]
		contours[ci].Holes = append(contours[ci].Holes, geom.EnsureCW(it.segs))
	}
	if len(open) > 0 && len(chains) == 0 && len(closed) == 0 {
		warnings = append(warnings, fmt.Sprintf("heal: %d segments did not form a closed contour", len(open)))
	}
	return contours, warnings
}

func interiorPoint(poly []geom.Vec) geom.Vec {
	if len(poly) == 0 {
		return geom.Vec{}
	}
	var c geom.Vec
	for _, p := range poly {
		c = c.Add(p)
	}
	c = c.Mul(1 / float64(len(poly)))
	if geom.RayCast(poly, c) {
		return c
	}
	// Step inward from the longest edge.
	best := 0.0
	bi := 0
	for i := range poly {
		d := poly[i].Dist(poly[(i+1)%len(poly)])
		if d > best {
			best = d
			bi = i
		}
	}
	a := poly[bi]
	b := poly[(bi+1)%len(poly)]
	mid := a.Add(b).Mul(0.5)
	n := b.Sub(a).Left().Unit()
	for _, s := range []float64{0.2, 0.5, 1, 2, 5} {
		for _, sign := range []float64{1, -1} {
			p := mid.Add(n.Mul(s * sign))
			if geom.RayCast(poly, p) {
				return p
			}
		}
	}
	bb := geom.Bounds(poly)
	for iy := 1; iy <= 6; iy++ {
		for ix := 1; ix <= 6; ix++ {
			p := geom.Vec{
				bb.MinX + bb.Width()*float64(ix)/7,
				bb.MinY + bb.Height()*float64(iy)/7,
			}
			if geom.RayCast(poly, p) {
				return p
			}
		}
	}
	return poly[0]
}

func trace(segs []geom.Seg, opt Options) ([][]geom.Seg, []string) {
	var warnings []string
	if len(segs) == 0 {
		return nil, nil
	}
	var nodes []node
	index := func(p geom.Vec) int {
		for i, n := range nodes {
			if n.p.Dist(p) <= opt.Snap {
				return i
			}
		}
		nodes = append(nodes, node{p: p})
		return len(nodes) - 1
	}
	edges := make([]edge, 0, len(segs))
	adj := map[int][]int{}
	for _, s := range segs {
		if s.Length() < 1e-8 {
			continue
		}
		a := index(s.A)
		b := index(s.B)
		if s.Kind == geom.Line {
			s.A = nodes[a].p
			s.B = nodes[b].p
		}
		if a == b && s.Kind == geom.Line {
			continue
		}
		edges = append(edges, edge{a: a, b: b, seg: s})
		id := len(edges) - 1
		adj[a] = append(adj[a], id)
		if a != b {
			adj[b] = append(adj[b], id)
		}
	}
	var loops [][]geom.Seg
	// Trace from dangling endpoints first, then leftover cycles.
	order := make([]int, 0, len(edges))
	for id := range edges {
		degA := len(adj[edges[id].a])
		degB := len(adj[edges[id].b])
		if degA == 1 || degB == 1 {
			order = append(order, id)
		}
	}
	for id := range edges {
		order = append(order, id)
	}
	for _, seed := range order {
		if edges[seed].used {
			continue
		}
		chain, closed := walk(&edges, adj, nodes, seed)
		if len(chain) == 0 {
			continue
		}
		if !closed {
			a := chain[0].A
			b := chain[len(chain)-1].B
			if a.Dist(b) <= opt.Bridge && a.Dist(b) > 1e-9 {
				chain = append(chain, geom.LineSeg(b, a))
				closed = true
				warnings = append(warnings, fmt.Sprintf("heal: bridged a %.3f mm gap", a.Dist(b)))
			} else if a.Dist(b) <= 1e-9 {
				closed = true
			}
		}
		if !closed {
			warnings = append(warnings, fmt.Sprintf("heal: discarded an open chain of %d segments", len(chain)))
			continue
		}
		loops = append(loops, chain)
	}
	return loops, warnings
}

func walk(edges *[]edge, adj map[int][]int, nodes []node, seed int) ([]geom.Seg, bool) {
	e := &(*edges)[seed]
	e.used = true
	startNode := e.a
	cur := e.b
	seg := e.seg
	// Start at a dangling end when there is one, so the chain grows forward.
	if e.a != e.b && unusedDegree(edges, adj, e.a) > unusedDegree(edges, adj, e.b) {
		startNode = e.b
		cur = e.a
		seg = seg.Reverse()
	}
	seg = snapLine(seg, nodes[startNode].p, nodes[cur].p)
	chain := []geom.Seg{seg}
	prev := startNode
	guard := 0
	for guard < len(*edges)+2 {
		guard++
		if cur == startNode {
			return chain, true
		}
		nxt := pick(edges, adj, cur, prev)
		if nxt < 0 {
			return chain, false
		}
		ne := &(*edges)[nxt]
		ne.used = true
		step := ne.seg
		joint := cur
		if ne.a == joint {
			cur = ne.b
		} else {
			step = step.Reverse()
			cur = ne.a
		}
		step = snapLine(step, nodes[joint].p, nodes[cur].p)
		chain = append(chain, step)
		prev = joint
	}
	return chain, cur == startNode
}

func snapLine(s geom.Seg, a, b geom.Vec) geom.Seg {
	if s.Kind != geom.Line {
		return s
	}
	s.A, s.B = a, b
	return s
}

func unusedDegree(edges *[]edge, adj map[int][]int, n int) int {
	d := 0
	for _, id := range adj[n] {
		if !(*edges)[id].used {
			d++
		}
	}
	return d
}

func pick(edges *[]edge, adj map[int][]int, node, prev int) int {
	cands := []int{}
	for _, id := range adj[node] {
		if !(*edges)[id].used {
			cands = append(cands, id)
		}
	}
	if len(cands) == 0 {
		return -1
	}
	if len(cands) == 1 {
		return cands[0]
	}
	// Continue as straight as possible.
	in := incomingDir(edges, node, prev)
	best := cands[0]
	bestDot := math.Inf(-1)
	for _, id := range cands {
		e := (*edges)[id]
		dir := e.seg.B.Sub(e.seg.A)
		if e.b == node {
			dir = e.seg.A.Sub(e.seg.B)
		}
		dir = dir.Unit()
		d := in.Dot(dir)
		if d > bestDot {
			bestDot = d
			best = id
		}
	}
	return best
}

func incomingDir(edges *[]edge, node, prev int) geom.Vec {
	if prev < 0 || prev == node {
		return geom.Vec{1, 0}
	}
	// Direction we arrived along is not stored; approximate from the last used edge between prev and node.
	for i := range *edges {
		e := (*edges)[i]
		if !e.used {
			continue
		}
		if e.a == prev && e.b == node {
			return e.seg.B.Sub(e.seg.A).Unit()
		}
		if e.b == prev && e.a == node {
			return e.seg.A.Sub(e.seg.B).Unit()
		}
	}
	return geom.Vec{1, 0}
}
