package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"flatsmith/internal/dxf"
)

func TestUIAndNestAPI(t *testing.T) {
	h := Handler()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "Run Nest") {
		t.Fatalf("index %d %s", rr.Code, rr.Body.String()[:min(80, rr.Body.Len())])
	}
	if !strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
		t.Fatal(rr.Header().Get("Content-Type"))
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	var health map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["ok"] != true || health["engine"] != "go" {
		t.Fatalf("health %#v", health)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/samples", nil))
	var samples []map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &samples); err != nil {
		t.Fatal(err)
	}
	if len(samples) != 8 {
		t.Fatalf("samples %d", len(samples))
	}
	w := dxf.NewWriter()
	w.Rect("OUTER", 0, 0, 40, 20)
	body := map[string]any{
		"sheetW": 100, "sheetH": 40, "margin": 0, "spacing": 0, "kerf": 0,
		"rotation": "free", "machine": "laser", "leadIn": 3, "leadOut": 1,
		"tabCount": 0, "tabWidth": 0, "commonLine": false, "includeDXF": true,
		"parts": []map[string]any{{
			"name": "pad", "qty": 2, "format": "dxf", "data": string(w.Bytes()),
		}},
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/nest", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("nest %d %s", rr.Code, rr.Body.String())
	}
	var res map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res["sheetCount"].(float64) != 1 {
		t.Fatalf("sheets %#v", res["sheetCount"])
	}
	gcode, _ := res["gcode"].(string)
	if !strings.Contains(gcode, "M03") || !strings.Contains(gcode, "G21") {
		t.Fatal("gcode missing")
	}
	if _, ok := res["dxf"].(string); !ok {
		t.Fatal("missing dxf")
	}
	// No permissive CORS header.
	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unexpected CORS header")
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/secret.txt", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("missing file %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/../go.mod", nil))
	if rr.Code == http.StatusOK {
		t.Fatalf("path traversal served a file")
	}
}

func TestImportRejectsGarbage(t *testing.T) {
	h := Handler()
	raw := `{"name":"x.dxf","format":"dxf","data":"this is not dxf"}`
	req := httptest.NewRequest(http.MethodPost, "/api/import", strings.NewReader(raw))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatalf("body %s", rr.Body.String())
	}
	var res map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res["error"] == "" {
		t.Fatal("missing error")
	}
}

func TestBodyLimit(t *testing.T) {
	h := Handler()
	payload := `{"sheetW":100,"sheetH":100,"rotation":"free","machine":"laser","parts":[{"name":"a","qty":1,"format":"dxf","data":"` +
		strings.Repeat("x", (8<<20)+32) + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/nest", strings.NewReader(payload))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatal("oversized body was accepted")
	}
}
