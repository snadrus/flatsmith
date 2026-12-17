package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flatsmith/internal/dxf"
)

func TestCLINestPostAndSamples(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"export-samples", "--dir", dir}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 8 {
		t.Fatalf("sample files %d", len(entries))
	}
	w := dxf.NewWriter()
	w.Rect("OUTER", 0, 0, 30, 20)
	dxfPath := filepath.Join(dir, "pad.dxf")
	if err := os.WriteFile(dxfPath, w.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	gcodePath := filepath.Join(dir, "pad.nc")
	dxfOut := filepath.Join(dir, "nest.dxf")
	stdout, _, err := capture(func() error {
		return run([]string{
			"nest", "--sheet", "80x50", "--margin", "0", "--spacing", "0", "--kerf", "0",
			"--tabs", "0", "--gcode", gcodePath, "--dxf", dxfOut, dxfPath + ":2",
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "sheets") || !strings.Contains(stdout, "utilization") {
		t.Fatalf("report:\n%s", stdout)
	}
	gcode, err := os.ReadFile(gcodePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gcode), "G21") || !strings.Contains(string(gcode), "M03") {
		t.Fatalf("gcode:\n%s", gcode)
	}
	nestDXF, err := os.ReadFile(dxfOut)
	if err != nil || !strings.Contains(string(nestDXF), "SECTION") {
		t.Fatal("nest dxf")
	}
	posted, _, err := capture(func() error {
		return run([]string{"post", "--sheet", "80x50", "--margin", "0", "--spacing", "0", "--tabs", "0", "--machine", "plasma", dxfPath + ":1"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(posted, "M07") || !strings.Contains(posted, "M08") {
		t.Fatalf("plasma post:\n%s", posted)
	}
	if err := run([]string{"help"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"nope"}); err == nil {
		t.Fatal("expected unknown command")
	}
}

func capture(fn func() error) (string, string, error) {
	outR, outW, err := os.Pipe()
	if err != nil {
		return "", "", err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		return "", "", err
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	runErr := fn()
	outW.Close()
	errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	ob, _ := io.ReadAll(outR)
	eb, _ := io.ReadAll(errR)
	return string(ob), string(eb), runErr
}
