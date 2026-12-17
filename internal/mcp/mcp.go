// Package mcp serves Flatsmith as a stdio JSON-RPC server (protocol 2024-11-05).
// Logs stay on stderr. stdin and stdout are framed with Content-Length.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"

	"flatsmith/internal/job"
)

const protocol = "2024-11-05"

// Server holds one session: imported parts, sheet settings, and the last nest.
type Server struct {
	mu    sync.Mutex
	opt   job.Request
	parts []job.InputPart
	last  *job.Result
}

// New returns a session with the demo sheet defaults.
func New() *Server {
	return &Server{opt: job.DefaultOptions()}
}

// Serve reads framed messages until EOF.
func Serve(r io.Reader, w io.Writer) error {
	return New().Serve(r, w)
}

// Serve runs the session on r and w.
func (s *Server) Serve(r io.Reader, w io.Writer) error {
	in := bufio.NewReader(r)
	out := bufio.NewWriter(w)
	for {
		msg, err := readMessage(in)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "flatsmith mcp: %v\n", err)
			return err
		}
		resp := s.handle(msg)
		if resp == nil {
			continue
		}
		if err := writeMessage(out, resp); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
	}
}

type rpcRequest struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id"`
	Method  string           `json:"method"`
	Params  json.RawMessage  `json:"params"`
}

func (s *Server) handle(msg []byte) []byte {
	var req rpcRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		return rpcError(nil, -32700, "parse error")
	}
	if req.ID == nil {
		return nil
	}
	switch req.Method {
	case "initialize":
		return rpcResult(req.ID, map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "flatsmith", "version": "0.1.0"},
		})
	case "ping":
		return rpcResult(req.ID, map[string]any{})
	case "tools/list":
		return rpcResult(req.ID, map[string]any{"tools": toolDefs()})
	case "tools/call":
		return s.call(req.ID, req.Params)
	default:
		return rpcError(req.ID, -32601, "method not found")
	}
}

func (s *Server) call(id *json.RawMessage, params json.RawMessage) []byte {
	var in struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &in); err != nil {
			return rpcError(id, -32602, err.Error())
		}
	}
	text, err := s.tool(in.Name, in.Arguments)
	if err != nil {
		return rpcResult(id, map[string]any{
			"content": []map[string]any{{"type": "text", "text": err.Error()}},
			"isError": true,
		})
	}
	return rpcResult(id, map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": false,
	})
}

func (s *Server) tool(name string, args json.RawMessage) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw map[string]any
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &raw); err != nil {
			return "", err
		}
	}
	switch name {
	case "list_samples":
		views, err := job.SampleViews()
		if err != nil {
			return "", err
		}
		type row struct {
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
		}
		out := make([]row, len(views))
		for i, v := range views {
			out[i] = row{v.Name, v.File, v.Format, v.Qty, v.Grain, v.Note, v.Area, v.Width, v.Height, v.Holes}
		}
		return pretty(out)
	case "import_part":
		data, _ := raw["data"].(string)
		if strings.TrimSpace(data) == "" {
			return "", fmt.Errorf("import_part requires data")
		}
		name, _ := raw["name"].(string)
		format, _ := raw["format"].(string)
		prev, err := job.Import(name, format, data)
		if err != nil {
			return "", err
		}
		if truthy(raw["replace"]) {
			s.parts = nil
		}
		qty := 1
		if n, ok := num(raw["qty"]); ok && n > 0 {
			qty = int(n)
		}
		s.parts = append(s.parts, job.InputPart{
			Name: prev.Name, Qty: qty, Lock: truthy(raw["lock"]), Grain: truthy(raw["grain"]),
			Format: prev.Format, Data: data,
		})
		return pretty(map[string]any{
			"name": prev.Name, "format": prev.Format, "qty": qty,
			"area": prev.Area, "width": prev.Width, "height": prev.Height,
			"holes": prev.Holes, "warnings": prev.Warnings, "imported": len(s.parts),
		})
	case "set_sheet":
		applySheet(&s.opt, raw)
		return pretty(sheetEcho(s.opt))
	case "run_nest":
		req := s.opt
		req.IncludeDXF = true
		if truthy(raw["useSamples"]) || len(s.parts) == 0 {
			req.UseSamples = true
			req.Parts = nil
		} else {
			req.UseSamples = false
			req.Parts = append([]job.InputPart(nil), s.parts...)
		}
		res, err := job.Execute(req)
		if err != nil {
			return "", err
		}
		s.last = &res
		return pretty(reportOf(res))
	case "get_report":
		if s.last == nil {
			return "", fmt.Errorf("no nest yet; call run_nest")
		}
		return pretty(reportOf(*s.last))
	case "get_remnant":
		if s.last == nil {
			return "", fmt.Errorf("no nest yet; call run_nest")
		}
		type rem struct {
			Sheet   int     `json:"sheet"`
			Area    float64 `json:"area"`
			Points  int     `json:"points"`
			Polygon []struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"polygon"`
		}
		var out []rem
		for _, sh := range s.last.Sheets {
			r := rem{Sheet: sh.Index, Area: sh.RemnantArea, Points: len(sh.Remnant)}
			for _, p := range sh.Remnant {
				r.Polygon = append(r.Polygon, struct {
					X float64 `json:"x"`
					Y float64 `json:"y"`
				}{p.X, p.Y})
			}
			out = append(out, r)
		}
		return pretty(out)
	case "export_gcode":
		if s.last == nil {
			return "", fmt.Errorf("no nest yet; call run_nest")
		}
		return s.last.GCode, nil
	case "export_dxf":
		if s.last == nil || s.last.DXF == "" {
			return "", fmt.Errorf("no nest yet; call run_nest")
		}
		return s.last.DXF, nil
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func reportOf(res job.Result) map[string]any {
	return map[string]any{
		"machine":          res.Machine,
		"sheets":           res.SheetCount,
		"utilization":      res.Utilization,
		"partArea":         res.PartArea,
		"cutLength":        res.CutLength,
		"rapidLength":      res.RapidLength,
		"pierceCount":      res.PierceCount,
		"hitCount":         res.HitCount,
		"toolChanges":      res.ToolChanges,
		"tools":            res.Tools,
		"cycleSec":         res.CycleSec,
		"remnantArea":      res.RemnantArea,
		"skeletonArea":     res.SkeletonArea,
		"commonLineLength": res.CommonLineLength,
		"resolution":       res.Resolution,
		"warnings":         res.Warnings,
	}
}

func applySheet(opt *job.Request, raw map[string]any) {
	if v, ok := num(raw["width"]); ok {
		opt.SheetW = v
	}
	if v, ok := num(raw["height"]); ok {
		opt.SheetH = v
	}
	if v, ok := num(raw["sheetW"]); ok {
		opt.SheetW = v
	}
	if v, ok := num(raw["sheetH"]); ok {
		opt.SheetH = v
	}
	if v, ok := num(raw["margin"]); ok {
		opt.Margin = v
	}
	if v, ok := num(raw["spacing"]); ok {
		opt.Spacing = v
	}
	if v, ok := num(raw["kerf"]); ok {
		opt.Kerf = v
	}
	if v, ok := raw["machine"].(string); ok && v != "" {
		opt.Machine = v
	}
	if v, ok := raw["rotation"].(string); ok && v != "" {
		opt.Rotation = v
	}
	if v, ok := num(raw["leadIn"]); ok {
		opt.LeadIn = v
	}
	if v, ok := num(raw["leadOut"]); ok {
		opt.LeadOut = v
	}
	if v, ok := num(raw["tabCount"]); ok {
		opt.TabCount = int(v)
	}
	if v, ok := num(raw["tabWidth"]); ok {
		opt.TabWidth = v
	}
	if _, ok := raw["commonLine"]; ok {
		opt.CommonLine = truthy(raw["commonLine"])
	}
}

func sheetEcho(opt job.Request) map[string]any {
	return map[string]any{
		"sheetW": opt.SheetW, "sheetH": opt.SheetH, "margin": opt.Margin,
		"spacing": opt.Spacing, "kerf": opt.Kerf, "machine": opt.Machine,
		"rotation": opt.Rotation, "leadIn": opt.LeadIn, "leadOut": opt.LeadOut,
		"tabCount": opt.TabCount, "tabWidth": opt.TabWidth, "commonLine": opt.CommonLine,
	}
}

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return t == "true" || t == "1" || t == "yes"
	default:
		return false
	}
}

func pretty(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func toolDefs() []map[string]any {
	return []map[string]any{
		tool("list_samples", "List the bundled industrial flat patterns (name, size, holes, default quantity).", `{"type":"object","properties":{}}`),
		tool("import_part", "Import one DXF or SVG flat pattern into the session.", `{
			"type":"object",
			"properties":{
				"name":{"type":"string"},
				"format":{"type":"string","enum":["dxf","svg"]},
				"data":{"type":"string","description":"DXF or SVG text"},
				"qty":{"type":"integer"},
				"lock":{"type":"boolean","description":"Lock rotation at 0 degrees"},
				"replace":{"type":"boolean","description":"Drop previously imported parts first"}
			},
			"required":["data"]
		}`),
		tool("set_sheet", "Set sheet size, margin, spacing, kerf, machine, and rotation.", `{
			"type":"object",
			"properties":{
				"width":{"type":"number"},
				"height":{"type":"number"},
				"margin":{"type":"number"},
				"spacing":{"type":"number"},
				"kerf":{"type":"number"},
				"machine":{"type":"string","enum":["laser","plasma","punch"]},
				"rotation":{"type":"string","enum":["free","grain","lock"]},
				"leadIn":{"type":"number"},
				"leadOut":{"type":"number"},
				"tabCount":{"type":"integer"},
				"tabWidth":{"type":"number"},
				"commonLine":{"type":"boolean"}
			}
		}`),
		tool("run_nest", "Nest imported parts, or the bundled samples when useSamples is true or nothing has been imported. Returns utilization, sheet count, cut length, and cycle time.", `{
			"type":"object",
			"properties":{"useSamples":{"type":"boolean"}}
		}`),
		tool("get_report", "Return the last nest report: utilization, sheets, cut length, pierces or hits, cycle time, remnant area.", `{"type":"object","properties":{}}`),
		tool("get_remnant", "Return the usable remnant polygon of each sheet from the last nest.", `{"type":"object","properties":{}}`),
		tool("export_gcode", "Return the posted G-code for the last nest.", `{"type":"object","properties":{}}`),
		tool("export_dxf", "Return a DXF of the nested sheets, holes, lead-ins, and remnant.", `{"type":"object","properties":{}}`),
	}
}

func tool(name, desc, schema string) map[string]any {
	var input any
	if err := json.Unmarshal([]byte(schema), &input); err != nil {
		input = map[string]any{"type": "object"}
	}
	return map[string]any{"name": name, "description": desc, "inputSchema": input}
}

func rpcResult(id *json.RawMessage, result any) []byte {
	out := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage("null"), "result": result}
	if id != nil {
		out["id"] = *id
	}
	b, _ := json.Marshal(out)
	return b
}

func rpcError(id *json.RawMessage, code int, msg string) []byte {
	out := map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage("null"),
		"error":   map[string]any{"code": code, "message": msg},
	}
	if id != nil {
		out["id"] = *id
	}
	b, _ := json.Marshal(out)
	return b
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	n := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if len(line) >= 15 && strings.EqualFold(line[:15], "content-length:") {
			v, err := strconv.Atoi(strings.TrimSpace(line[15:]))
			if err != nil {
				return nil, fmt.Errorf("mcp: content-length: %w", err)
			}
			n = v
		}
	}
	if n < 0 || n > 12<<20 {
		return nil, fmt.Errorf("mcp: content-length %d out of range", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeMessage(w io.Writer, body []byte) error {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}
