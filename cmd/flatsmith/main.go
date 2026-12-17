// Command flatsmith nests sheet-metal parts and posts laser, plasma, or turret-punch programs.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"flatsmith/internal/job"
	"flatsmith/internal/mcp"
	"flatsmith/internal/samples"
	"flatsmith/internal/server"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "flatsmith: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(os.Stderr, usage)
		if len(args) == 0 {
			return fmt.Errorf("expected a command")
		}
		return nil
	}
	switch args[0] {
	case "serve":
		return cmdServe(args[1:])
	case "nest":
		return cmdNest(args[1:], false)
	case "post":
		return cmdNest(args[1:], true)
	case "mcp":
		return mcp.Serve(os.Stdin, os.Stdout)
	case "export-samples":
		return cmdExport(args[1:])
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

const usage = `Flatsmith — sheet-metal nesting and laser / plasma / turret-punch CAM

  flatsmith serve [--addr 127.0.0.1:8787]
  flatsmith nest  [--sheet 1000x600] [--margin 6] [--spacing 3] [--kerf 0.2]
                  [--machine laser|plasma|punch] [--rotation free|grain|lock]
                  [--gcode out.nc] [--dxf nest.dxf] [file.dxf:qty ...]
  flatsmith post  (same flags as nest; G-code is written to stdout)
  flatsmith mcp
  flatsmith export-samples [--dir samples]

With no part files, nest and post use the bundled industrial samples.
`

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:8787", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return server.Listen(*addr)
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export-samples", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dir := fs.String("dir", "samples", "output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := samples.WriteDir(*dir); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote samples to %s\n", *dir)
	return nil
}

func cmdNest(args []string, gcodeStdout bool) error {
	fs := flag.NewFlagSet("nest", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sheet := fs.String("sheet", "1000x600", "sheet size WxH millimetres")
	margin := fs.Float64("margin", 6, "edge margin mm")
	spacing := fs.Float64("spacing", 3, "part-to-part spacing mm")
	kerf := fs.Float64("kerf", 0.2, "kerf mm")
	machine := fs.String("machine", "laser", "laser, plasma, or punch")
	rotation := fs.String("rotation", "free", "free, grain, or lock")
	leadIn := fs.Float64("lead-in", 4, "lead-in length mm")
	leadOut := fs.Float64("lead-out", 2, "lead-out length mm")
	tabs := fs.Int("tabs", 2, "micro-tabs on each outer profile")
	tabW := fs.Float64("tab-width", 2, "micro-tab width mm")
	common := fs.Bool("common-line", true, "skip the second cut on a shared straight edge")
	gcodePath := fs.String("gcode", "", "write G-code to this file")
	dxfPath := fs.String("dxf", "", "write a DXF of the nest to this file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	w, h, err := parseSheet(*sheet)
	if err != nil {
		return err
	}
	req := job.DefaultOptions()
	req.SheetW, req.SheetH = w, h
	req.Margin, req.Spacing, req.Kerf = *margin, *spacing, *kerf
	req.Machine, req.Rotation = *machine, *rotation
	req.LeadIn, req.LeadOut = *leadIn, *leadOut
	req.TabCount, req.TabWidth = *tabs, *tabW
	req.CommonLine = *common
	req.IncludeDXF = true
	if fs.NArg() == 0 {
		req.UseSamples = true
	} else {
		parts, err := readPartArgs(fs.Args())
		if err != nil {
			return err
		}
		req.Parts = parts
	}
	res, err := job.Execute(req)
	if err != nil {
		return err
	}
	report := formatReport(res)
	if gcodeStdout {
		fmt.Fprint(os.Stdout, res.GCode)
		fmt.Fprint(os.Stderr, report)
	} else {
		fmt.Fprint(os.Stdout, report)
	}
	if *gcodePath != "" {
		if err := os.WriteFile(*gcodePath, []byte(res.GCode), 0o644); err != nil {
			return err
		}
	}
	if *dxfPath != "" {
		if err := os.WriteFile(*dxfPath, []byte(res.DXF), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func readPartArgs(args []string) ([]job.InputPart, error) {
	var parts []job.InputPart
	for _, arg := range args {
		path, qty, err := splitQty(arg)
		if err != nil {
			return nil, err
		}
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if st.Size() > 4<<20 {
			return nil, fmt.Errorf("%s is larger than 4 MB", path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		format := "dxf"
		if strings.EqualFold(filepath.Ext(path), ".svg") || strings.Contains(string(b), "<svg") {
			format = "svg"
		}
		parts = append(parts, job.InputPart{
			Name: name, Qty: qty, Format: format, Data: string(b),
		})
	}
	return parts, nil
}

func splitQty(arg string) (string, int, error) {
	path := arg
	qty := 1
	if i := strings.LastIndex(arg, ":"); i > 0 {
		if n, err := strconv.Atoi(arg[i+1:]); err == nil {
			path = arg[:i]
			qty = n
		}
	}
	if qty < 1 || qty > 400 {
		return "", 0, fmt.Errorf("quantity for %s must be 1–400", path)
	}
	return path, qty, nil
}

func parseSheet(s string) (float64, float64, error) {
	s = strings.ToLower(strings.ReplaceAll(s, "×", "x"))
	s = strings.ReplaceAll(s, "*", "x")
	a, b, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, fmt.Errorf("sheet %q must look like 1000x600", s)
	}
	w, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	h, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("sheet %q must look like 1000x600", s)
	}
	return w, h, nil
}

func formatReport(res job.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "machine        %s\n", res.Machine)
	fmt.Fprintf(&b, "sheets         %d\n", res.SheetCount)
	fmt.Fprintf(&b, "utilization    %.1f%%\n", res.Utilization*100)
	fmt.Fprintf(&b, "part area      %.0f mm²\n", res.PartArea)
	fmt.Fprintf(&b, "cut length     %.0f mm\n", res.CutLength)
	fmt.Fprintf(&b, "rapid length   %.0f mm\n", res.RapidLength)
	fmt.Fprintf(&b, "pierces        %d\n", res.PierceCount)
	fmt.Fprintf(&b, "hits           %d\n", res.HitCount)
	fmt.Fprintf(&b, "tool changes   %d\n", res.ToolChanges)
	fmt.Fprintf(&b, "common line    %.0f mm\n", res.CommonLineLength)
	fmt.Fprintf(&b, "cycle          %.1f s\n", res.CycleSec)
	fmt.Fprintf(&b, "remnant        %.0f mm²\n", res.RemnantArea)
	fmt.Fprintf(&b, "skeleton       %.0f mm²\n", res.SkeletonArea)
	for _, warn := range res.Warnings {
		fmt.Fprintf(&b, "warning        %s\n", warn)
	}
	return b.String()
}
