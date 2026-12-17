package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"flatsmith/internal/dxf"
)

type pipeClient struct {
	w  io.WriteCloser
	br *bufio.Reader
}

func newClient(t *testing.T) *pipeClient {
	t.Helper()
	upR, upW := io.Pipe()
	downR, downW := io.Pipe()
	go func() {
		_ = Serve(upR, downW)
		downW.Close()
	}()
	return &pipeClient{w: upW, br: bufio.NewReader(downR)}
}

func (c *pipeClient) send(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmtWrite(c.w, b); err != nil {
		t.Fatal(err)
	}
}

func fmtWrite(w io.Writer, b []byte) (int, error) {
	if _, err := io.WriteString(w, "Content-Length: "+itoa(len(b))+"\r\n\r\n"); err != nil {
		return 0, err
	}
	return w.Write(b)
}

func itoa(n int) string {
	return strings.TrimLeft(strings.ReplaceAll(strings.ReplaceAll(
		jsonNumber(n), " ", ""), "\n", ""), " ")
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (c *pipeClient) recv(t *testing.T) map[string]any {
	t.Helper()
	msg, err := readMessage(c.br)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(msg, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func toolText(t *testing.T, resp map[string]any) string {
	t.Helper()
	if resp["error"] != nil {
		t.Fatalf("rpc error %#v", resp["error"])
	}
	result, _ := resp["result"].(map[string]any)
	if result == nil {
		t.Fatalf("no result %#v", resp)
	}
	if result["isError"] == true {
		t.Fatalf("tool error %#v", result["content"])
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatal("empty content")
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	return text
}

func TestMCPImportNestExport(t *testing.T) {
	c := newClient(t)
	defer c.w.Close()
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": protocol, "capabilities": map[string]any{}},
	})
	init := c.recv(t)
	result := init["result"].(map[string]any)
	if result["protocolVersion"] != protocol {
		t.Fatalf("protocol %#v", result["protocolVersion"])
	}
	c.send(t, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	c.send(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	list := c.recv(t)
	tools := list["result"].(map[string]any)["tools"].([]any)
	got := map[string]bool{}
	for _, raw := range tools {
		got[raw.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"list_samples", "import_part", "set_sheet", "run_nest", "get_report", "get_remnant", "export_gcode", "export_dxf"} {
		if !got[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
	w := dxf.NewWriter()
	w.Rect("OUTER", 0, 0, 40, 20)
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "import_part", "arguments": map[string]any{
			"name": "pad", "format": "dxf", "qty": 2, "data": string(w.Bytes()),
		}},
	})
	if !strings.Contains(toolText(t, c.recv(t)), "pad") {
		t.Fatal("import reply")
	}
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "tools/call",
		"params": map[string]any{"name": "set_sheet", "arguments": map[string]any{
			"width": 100, "height": 50, "margin": 0, "spacing": 0, "kerf": 0,
			"machine": "laser", "rotation": "free", "tabCount": 0,
		}},
	})
	toolText(t, c.recv(t))
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 5, "method": "tools/call",
		"params": map[string]any{"name": "run_nest", "arguments": map[string]any{}},
	})
	report := toolText(t, c.recv(t))
	if !strings.Contains(report, `"sheets": 1`) {
		t.Fatalf("report %s", report)
	}
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 6, "method": "tools/call",
		"params": map[string]any{"name": "export_gcode"},
	})
	g := toolText(t, c.recv(t))
	if !strings.Contains(g, "M03") || !strings.Contains(g, "G21") {
		t.Fatalf("gcode %s", g)
	}
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{"name": "get_remnant"},
	})
	rem := toolText(t, c.recv(t))
	if !strings.Contains(rem, "polygon") {
		t.Fatalf("remnant %s", rem)
	}
	c.send(t, map[string]any{
		"jsonrpc": "2.0", "id": 8, "method": "tools/call",
		"params": map[string]any{"name": "export_dxf"},
	})
	dx := toolText(t, c.recv(t))
	if !strings.Contains(dx, "SECTION") {
		t.Fatal("dxf export")
	}
}
