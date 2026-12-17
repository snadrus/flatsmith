// Package job runs a nest and the matching laser, plasma, or turret-punch program.
// The CLI, HTTP API, MCP server, and WASM build all call Execute.
package job

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"flatsmith/internal/cam"
	"flatsmith/internal/geom"
	"flatsmith/internal/model"
	"flatsmith/internal/nest"
	"flatsmith/internal/post"
	"flatsmith/internal/punch"
	"flatsmith/internal/samples"
)

const (
	maxPartBytes = 4 << 20
	maxParts     = 40
	maxQty       = 400
	maxInstances = 500
	maxSheet     = 20000.0
)

// Request is a nesting job. Dimensions are millimetres.
type Request struct {
	SheetW     float64     `json:"sheetW"`
	SheetH     float64     `json:"sheetH"`
	Margin     float64     `json:"margin"`
	Spacing    float64     `json:"spacing"`
	Kerf       float64     `json:"kerf"`
	Rotation   string      `json:"rotation"`
	Machine    string      `json:"machine"`
	LeadIn     float64     `json:"leadIn"`
	LeadOut    float64     `json:"leadOut"`
	TabCount   int         `json:"tabCount"`
	TabWidth   float64     `json:"tabWidth"`
	CommonLine bool        `json:"commonLine"`
	IncludeDXF bool        `json:"includeDXF"`
	UseSamples bool        `json:"useSamples"`
	Parts      []InputPart `json:"parts"`
}

// InputPart is one uploaded or overridden flat pattern.
type InputPart struct {
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Lock   bool   `json:"lock"`
	Grain  bool   `json:"grain"`
	Format string `json:"format"`
	Data   string `json:"data"`
}

// Ring is a tessellated loop. Hole rings sit inside an outer.
type Ring struct {
	Pts  []geom.Vec `json:"pts"`
	Hole bool       `json:"hole,omitempty"`
}

// Placed is one nested instance, ready to draw.
type Placed struct {
	Name     string  `json:"name"`
	ID       string  `json:"id"`
	Instance int     `json:"instance"`
	Rotation float64 `json:"rotation"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Area     float64 `json:"area"`
	Color    int     `json:"color"`
	Rings    []Ring  `json:"rings"`
}

// Sheet is one plate.
type Sheet struct {
	Index        int         `json:"index"`
	Width        float64     `json:"width"`
	Height       float64     `json:"height"`
	Utilization  float64     `json:"utilization"`
	PartArea     float64     `json:"partArea"`
	SkeletonArea float64     `json:"skeletonArea"`
	RemnantArea  float64     `json:"remnantArea"`
	Remnant      []geom.Vec  `json:"remnant"`
	Parts        []Placed    `json:"parts"`
	Moves        []cam.Move  `json:"moves"`
	Hits         []punch.Hit `json:"hits"`
	CutLength    float64     `json:"cutLength"`
	RapidLength  float64     `json:"rapidLength"`
	Pierces      int         `json:"pierces"`
	HitCount     int         `json:"hitCount"`
	ToolChanges  int         `json:"toolChanges"`
}

// Result is the nest, the toolpath, and the posted program.
type Result struct {
	Sheets           []Sheet  `json:"sheets"`
	Utilization      float64  `json:"utilization"`
	SheetCount       int      `json:"sheetCount"`
	PartArea         float64  `json:"partArea"`
	CutLength        float64  `json:"cutLength"`
	RapidLength      float64  `json:"rapidLength"`
	PierceCount      int      `json:"pierceCount"`
	HitCount         int      `json:"hitCount"`
	ToolChanges      int      `json:"toolChanges"`
	Tools            []string `json:"tools,omitempty"`
	CycleSec         float64  `json:"cycleSec"`
	RemnantArea      float64  `json:"remnantArea"`
	SkeletonArea     float64  `json:"skeletonArea"`
	CommonLineLength float64  `json:"commonLineLength"`
	GCode            string   `json:"gcode"`
	DXF              string   `json:"dxf,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
	Machine          string   `json:"machine"`
	Resolution       float64  `json:"resolution"`
	SheetW           float64  `json:"sheetW"`
	SheetH           float64  `json:"sheetH"`
}

// Preview is the reply to an import.
type Preview struct {
	Name     string   `json:"name"`
	Format   string   `json:"format"`
	Area     float64  `json:"area"`
	Width    float64  `json:"width"`
	Height   float64  `json:"height"`
	Holes    int      `json:"holes"`
	Warnings []string `json:"warnings,omitempty"`
	Rings    []Ring   `json:"rings"`
}

// SampleView is one bundled part, including its source so the UI can resubmit it.
type SampleView struct {
	Name   string  `json:"name"`
	File   string  `json:"file"`
	Format string  `json:"format"`
	Qty    int     `json:"qty"`
	Grain  bool    `json:"grain"`
	Note   string  `json:"note"`
	Area   float64 `json:"area"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Holes  int     `json:"holes"`
	Data   string  `json:"data"`
	Rings  []Ring  `json:"rings"`
}

type loaded struct {
	id, name string
	qty      int
	lock     bool
	grain    bool
	color    int
	part     model.Part
}

// DefaultOptions is the demo plate: a 1000×600 mm sheet the bundled parts fill.
func DefaultOptions() Request {
	return Request{
		SheetW: 1000, SheetH: 600,
		Margin: 6, Spacing: 3, Kerf: 0.2,
		Rotation: "free", Machine: "laser",
		LeadIn: 4, LeadOut: 2,
		TabCount: 2, TabWidth: 2,
		CommonLine: true,
	}
}

// SampleViews returns the bundled parts for the sidebar.
func SampleViews() ([]SampleView, error) {
	parts, err := samples.All()
	if err != nil {
		return nil, err
	}
	out := make([]SampleView, len(parts))
	for i, p := range parts {
		holes := 0
		for _, c := range p.Model.Contours {
			holes += len(c.Holes)
		}
		out[i] = SampleView{
			Name: p.Name, File: p.File, Format: p.Format, Qty: p.Qty, Grain: p.Grain,
			Note: p.Note, Area: p.Model.Area,
			Width: p.Model.BBox.Width(), Height: p.Model.BBox.Height(),
			Holes: holes, Data: p.Source, Rings: ringsOf(p.Model.Contours),
		}
	}
	return out, nil
}

// Import parses one DXF or SVG flat pattern.
func Import(name, format, data string) (Preview, error) {
	if len(data) > maxPartBytes {
		return Preview{}, fmt.Errorf("file is larger than %d MB", maxPartBytes>>20)
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = sniff(name, data)
	}
	p, err := parse(name, format, data)
	if err != nil {
		return Preview{}, err
	}
	if err := tooBusy(p); err != nil {
		return Preview{}, err
	}
	holes := 0
	for _, c := range p.Contours {
		holes += len(c.Holes)
	}
	return Preview{
		Name: p.Name, Format: format, Area: p.Area,
		Width: p.BBox.Width(), Height: p.BBox.Height(),
		Holes: holes, Warnings: p.Warnings, Rings: ringsOf(p.Contours),
	}, nil
}

// Execute nests the job and posts a program.
func Execute(req Request) (Result, error) {
	req = fill(req)
	if err := validate(req); err != nil {
		return Result{}, err
	}
	loadedParts, err := resolve(req)
	if err != nil {
		return Result{}, err
	}
	machine := normMachine(req.Machine)
	nreq := nest.Request{
		SheetW: req.SheetW, SheetH: req.SheetH,
		Margin: req.Margin, Spacing: req.Spacing,
		Rotations:  globalAngles(req.Rotation),
		Resolution: chooseRes(req.SheetW, req.SheetH, req.Spacing),
	}
	colors := map[string]int{}
	nextColor := 0
	var warnings []string
	for _, lp := range loadedParts {
		if _, ok := colors[lp.name]; !ok {
			colors[lp.name] = nextColor
			nextColor++
		}
		warnings = append(warnings, lp.part.Warnings...)
		nreq.Parts = append(nreq.Parts, nest.Part{
			ID: lp.id, Name: lp.name, Qty: lp.qty, Lock: lp.lock,
			Contours: lp.part.Contours, Rotations: partAngles(req.Rotation, lp),
		})
	}
	packed, err := nest.Pack(nreq)
	if err != nil {
		return Result{}, err
	}
	if err := nest.Verify(nreq, packed); err != nil {
		return Result{}, err
	}
	byID := map[string]loaded{}
	for _, lp := range loadedParts {
		byID[lp.id] = lp
	}
	profile := post.ProfileFor(machine)
	var sheets []Sheet
	var posted []post.Sheet
	var tools []string
	seenTool := map[string]bool{}
	res := Result{
		Machine: machine, Resolution: packed.Resolution,
		SheetW: req.SheetW, SheetH: req.SheetH,
		PartArea: packed.PartArea, Utilization: packed.Utilization,
		SkeletonArea: packed.SkeletonArea, RemnantArea: packed.RemnantArea,
		SheetCount: len(packed.Sheets),
	}
	for _, sh := range packed.Sheets {
		out := Sheet{
			Index: sh.Index, Width: sh.Width, Height: sh.Height,
			Utilization: sh.Utilization, PartArea: sh.PartArea,
			SkeletonArea: sh.SkeletonArea, RemnantArea: sh.RemnantArea,
			Remnant: sh.Remnant,
		}
		var camParts []cam.Part
		var punchParts []punch.Part
		var geoms []post.PartGeom
		for _, pl := range sh.Placements {
			lp := byID[pl.PartID]
			world := transformAll(lp.part.Contours, pl.Rotation, pl.X, pl.Y)
			camParts = append(camParts, cam.Part{ID: pl.PartID, Name: pl.Name, Contours: world})
			punchParts = append(punchParts, punch.Part{Name: pl.Name, Contours: world})
			geoms = append(geoms, post.PartGeom{Name: pl.Name, Contours: world})
			out.Parts = append(out.Parts, Placed{
				Name: pl.Name, ID: pl.PartID, Instance: pl.Instance,
				Rotation: pl.Rotation, X: pl.X, Y: pl.Y, Area: pl.Area,
				Color: colors[pl.Name], Rings: ringsOf(world),
			})
		}
		ps := post.Sheet{
			Index: sh.Index, Width: sh.Width, Height: sh.Height,
			Remnant: sh.Remnant, Parts: geoms,
		}
		if machine == "punch" {
			plan := punch.Assign(punchParts, nil)
			out.Hits = plan.Hits
			out.HitCount = plan.HitCount
			out.ToolChanges = plan.ToolChanges
			ps.Hits = plan.Hits
			for _, tool := range plan.Tools {
				if !seenTool[tool] {
					seenTool[tool] = true
					tools = append(tools, tool)
				}
			}
			for i := 1; i < len(plan.Hits); i++ {
				out.RapidLength += math.Hypot(plan.Hits[i].X-plan.Hits[i-1].X, plan.Hits[i].Y-plan.Hits[i-1].Y)
			}
		} else {
			prog := cam.Plan(camParts, cam.Config{
				Kerf: req.Kerf, LeadIn: req.LeadIn, LeadOut: req.LeadOut,
				TabWidth: req.TabWidth, TabCount: req.TabCount,
				CommonLine: req.CommonLine, SheetW: sh.Width, SheetH: sh.Height,
			})
			out.Moves = prog.Moves
			out.CutLength = prog.CutLength
			out.RapidLength = prog.RapidLength
			out.Pierces = prog.PierceCount
			warnings = append(warnings, prog.Warnings...)
			res.CommonLineLength += prog.CommonLineLength
			ps.Moves = prog.Moves
		}
		res.CutLength += out.CutLength
		res.RapidLength += out.RapidLength
		res.PierceCount += out.Pierces
		res.HitCount += out.HitCount
		res.ToolChanges += out.ToolChanges
		res.CycleSec += profile.CycleSeconds(post.Stats{
			CutLength: out.CutLength, RapidLength: out.RapidLength,
			Pierces: out.Pierces, Hits: out.HitCount, ToolChanges: out.ToolChanges,
		})
		sheets = append(sheets, out)
		posted = append(posted, ps)
	}
	res.Sheets = sheets
	res.Tools = tools
	res.Warnings = compact(warnings)
	res.GCode = post.Program(profile, posted, res.Utilization)
	if req.IncludeDXF {
		res.DXF = string(post.NestDXF(posted))
	}
	return res, nil
}

// Dispatch is the WASM and embedded entry point. It always returns JSON.
func Dispatch(op, payload string) string {
	switch op {
	case "health":
		return `{"ok":true,"engine":"wasm"}`
	case "samples":
		v, err := SampleViews()
		if err != nil {
			return errJSON(err)
		}
		return mustJSON(v)
	case "import":
		var in struct {
			Name   string `json:"name"`
			Format string `json:"format"`
			Data   string `json:"data"`
		}
		if err := json.Unmarshal([]byte(payload), &in); err != nil {
			return errJSON(err)
		}
		prev, err := Import(in.Name, in.Format, in.Data)
		if err != nil {
			return errJSON(err)
		}
		return mustJSON(prev)
	case "nest":
		var req Request
		if payload != "" {
			if err := json.Unmarshal([]byte(payload), &req); err != nil {
				return errJSON(err)
			}
		}
		res, err := Execute(req)
		if err != nil {
			return errJSON(err)
		}
		return mustJSON(res)
	default:
		return errJSON(fmt.Errorf("unknown operation %q", op))
	}
}

func errJSON(err error) string {
	return mustJSON(map[string]string{"error": err.Error()})
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"error":"encode failed"}`
	}
	return string(b)
}

func fill(req Request) Request {
	d := DefaultOptions()
	if req.SheetW == 0 {
		req.SheetW = d.SheetW
	}
	if req.SheetH == 0 {
		req.SheetH = d.SheetH
	}
	if req.Rotation == "" {
		req.Rotation = d.Rotation
	}
	if req.Machine == "" {
		req.Machine = d.Machine
	}
	if req.LeadIn == 0 {
		req.LeadIn = d.LeadIn
	}
	if req.LeadOut == 0 {
		req.LeadOut = d.LeadOut
	}
	if req.TabWidth == 0 && req.TabCount > 0 {
		req.TabWidth = d.TabWidth
	}
	return req
}

func validate(req Request) error {
	if req.SheetW < 10 || req.SheetH < 10 || req.SheetW > maxSheet || req.SheetH > maxSheet {
		return fmt.Errorf("sheet %.0f×%.0f mm is outside 10–%.0f mm", req.SheetW, req.SheetH, maxSheet)
	}
	if req.Margin < 0 || req.Spacing < 0 || req.Kerf < 0 {
		return fmt.Errorf("margin, spacing, and kerf must be >= 0")
	}
	if req.Kerf > 20 {
		return fmt.Errorf("kerf %.2f mm is larger than 20 mm", req.Kerf)
	}
	if req.Margin*2 >= req.SheetW || req.Margin*2 >= req.SheetH {
		return fmt.Errorf("margin %.1f mm leaves no usable sheet", req.Margin)
	}
	switch strings.ToLower(req.Rotation) {
	case "free", "grain", "lock":
	default:
		return fmt.Errorf("rotation %q must be free, grain, or lock", req.Rotation)
	}
	switch strings.ToLower(strings.TrimSpace(req.Machine)) {
	case "laser", "plasma", "punch", "turret", "turret-punch", "turret_punch":
	default:
		return fmt.Errorf("machine %q must be laser, plasma, or punch", req.Machine)
	}
	if len(req.Parts) > maxParts {
		return fmt.Errorf("%d parts exceeds the limit of %d", len(req.Parts), maxParts)
	}
	return nil
}

func resolve(req Request) ([]loaded, error) {
	if req.UseSamples || len(req.Parts) == 0 {
		return fromSamples(req.Parts)
	}
	var out []loaded
	names := map[string]int{}
	total := 0
	for _, in := range req.Parts {
		if len(in.Data) > maxPartBytes {
			return nil, fmt.Errorf("%s is larger than %d MB", in.Name, maxPartBytes>>20)
		}
		qty := in.Qty
		if qty == 0 {
			continue
		}
		if qty < 0 || qty > maxQty {
			return nil, fmt.Errorf("quantity %d for %s is outside 1–%d", qty, in.Name, maxQty)
		}
		format := in.Format
		if format == "" {
			format = sniff(in.Name, in.Data)
		}
		p, err := parse(in.Name, format, in.Data)
		if err != nil {
			return nil, err
		}
		if err := tooBusy(p); err != nil {
			return nil, err
		}
		names[p.Name]++
		id := p.Name
		if names[p.Name] > 1 {
			id = fmt.Sprintf("%s #%d", p.Name, names[p.Name])
		}
		out = append(out, loaded{
			id: id, name: p.Name, qty: qty, lock: in.Lock, grain: in.Grain, part: p,
		})
		total += qty
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no parts to nest")
	}
	if total > maxInstances {
		return nil, fmt.Errorf("%d instances exceeds the limit of %d", total, maxInstances)
	}
	return out, nil
}

func fromSamples(overrides []InputPart) ([]loaded, error) {
	cat, err := samples.All()
	if err != nil {
		return nil, err
	}
	over := map[string]InputPart{}
	for _, p := range overrides {
		over[p.Name] = p
	}
	var out []loaded
	total := 0
	for _, s := range cat {
		qty := s.Qty
		lock := false
		grain := s.Grain
		if o, ok := over[s.Name]; ok {
			if o.Qty == 0 {
				continue
			}
			qty = o.Qty
			lock = o.Lock
			grain = o.Grain
		}
		if qty < 0 || qty > maxQty {
			return nil, fmt.Errorf("quantity %d for %s is outside 1–%d", qty, s.Name, maxQty)
		}
		out = append(out, loaded{
			id: s.Name, name: s.Name, qty: qty, lock: lock, grain: grain, part: s.Model,
		})
		total += qty
	}
	if total == 0 {
		return nil, fmt.Errorf("no parts to nest")
	}
	if total > maxInstances {
		return nil, fmt.Errorf("%d instances exceeds the limit of %d", total, maxInstances)
	}
	return out, nil
}

func parse(name, format, data string) (model.Part, error) {
	format = strings.ToLower(format)
	switch format {
	case "dxf":
		return model.FromDXF(fallbackName(name, "part"), []byte(data))
	case "svg":
		return model.FromSVG(fallbackName(name, "part"), []byte(data))
	default:
		return model.Part{}, fmt.Errorf("unsupported format %q (use dxf or svg)", format)
	}
}

func fallbackName(name, def string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return def
	}
	return name
}

func sniff(name, data string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".svg") || strings.Contains(data, "<svg"):
		return "svg"
	default:
		return "dxf"
	}
}

func normMachine(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "plasma":
		return "plasma"
	case "punch", "turret", "turret-punch", "turret_punch":
		return "punch"
	default:
		return "laser"
	}
}

func globalAngles(rotation string) []float64 {
	switch strings.ToLower(rotation) {
	case "lock":
		return []float64{0}
	case "grain":
		return []float64{0, 180}
	default:
		return []float64{0, 90, 180, 270}
	}
}

func partAngles(rotation string, lp loaded) []float64 {
	if lp.lock || strings.EqualFold(rotation, "lock") {
		return []float64{0}
	}
	if lp.grain || strings.EqualFold(rotation, "grain") {
		return []float64{0, 180}
	}
	return []float64{0, 90, 180, 270}
}

func chooseRes(w, h, spacing float64) float64 {
	res := 2.0
	m := math.Max(w, h)
	switch {
	case m <= 150:
		res = 0.5
	case m <= 500:
		res = 1
	case m >= 2000:
		res = 2
	}
	if spacing > 0 && res > spacing {
		res = math.Max(0.5, spacing)
	}
	for res < 8 && (w*h)/(res*res) > 450000 {
		res *= 2
	}
	return res
}

func transformAll(in []geom.Contour, deg, x, y float64) []geom.Contour {
	out := make([]geom.Contour, len(in))
	for i, c := range in {
		out[i] = geom.Contour{Outer: xform(c.Outer, deg, x, y), Holes: make([][]geom.Seg, len(c.Holes))}
		for h, hole := range c.Holes {
			out[i].Holes[h] = xform(hole, deg, x, y)
		}
	}
	return out
}

func xform(segs []geom.Seg, deg, x, y float64) []geom.Seg {
	out := make([]geom.Seg, len(segs))
	for i, s := range segs {
		out[i] = s.Transform(deg, x, y)
	}
	return out
}

func ringsOf(contours []geom.Contour) []Ring {
	var rings []Ring
	for _, c := range contours {
		b := c.BodyPoly(0.45)
		if len(b.Outer) >= 3 {
			rings = append(rings, Ring{Pts: b.Outer})
		}
		for _, h := range b.Holes {
			if len(h) >= 3 {
				rings = append(rings, Ring{Pts: h, Hole: true})
			}
		}
	}
	return rings
}

func tooBusy(p model.Part) error {
	n := 0
	for _, c := range p.Contours {
		n += len(c.Outer)
		for _, h := range c.Holes {
			n += len(h)
		}
	}
	if len(p.Contours) > 200 || n > 8000 {
		return fmt.Errorf("%s has %d contours and %d segments; the limit is 200 contours and 8000 segments", p.Name, len(p.Contours), n)
	}
	return nil
}

func compact(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
