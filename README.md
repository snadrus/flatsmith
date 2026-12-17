# Flatsmith

Flatsmith is a sheet-metal and plate nesting prototype with laser, plasma, and turret-punch CAM. One Go binary serves the web UI, the CLI, and a stdio MCP server. The nesting engine, DXF/SVG import, toolpaths, and post are all in this repository. There are no third-party modules.

Licensed under **MIT OR Apache-2.0**. See [LICENSE](LICENSE) and [LICENSE-APACHE](LICENSE-APACHE).

## What it does

- Imports DXF (`LINE`, `ARC`, `CIRCLE`, `LWPOLYLINE` with bulges, `SPLINE`, old-style `POLYLINE`) and SVG flat patterns.
- Heals open contours, honors `$INSUNITS` (inch or millimetre), and reports area and bounds.
- Nests true shapes on rectangular sheets: margin, kerf, part spacing, 90° steps, grain lock (0°/180°), or a hard 0° lock. A part may sit in another part's hole when the void is large enough.
- Packs across multiple sheets and reports utilization, skeleton, and a usable remnant polygon.
- Builds a laser or plasma program: holes before outers, pierce points, lead-in and lead-out, micro-tabs, and common-line skips where two outers share a straight edge.
- Assigns turret tools (round, obround, rectangle, nibble) and counts hits and tool changes.
- Posts readable ISO G-code: laser `M03` / `G04` / `M05`, plasma `M07` / `M08` / `M09`, punch `M06` / `M12`.

Internal units are millimetres.

## Run the web UI

```bash
go run ./cmd/flatsmith serve --addr 127.0.0.1:8787
```

Open http://127.0.0.1:8787. Eight industrial parts are already loaded (L-bracket, gusset, enclosure panel, slotted plate, irregular flange, corner stiffener, vent cover, motor mount). Choose Laser, Plasma, or Turret punch and press **Run Nest**. Scroll to zoom, drag to pan, and press space to play the cut or the punch hits. G-code and a DXF of the nest download from the program panel.

The demo sheet is 1000×600 mm so the parts fill the plate. Sheet size, margin, spacing, and kerf are editable; a 1250×2500 mm plate is one field change away.

## CLI

```bash
go build -o bin/flatsmith ./cmd/flatsmith

bin/flatsmith nest --sheet 1000x600 --machine laser
bin/flatsmith nest --sheet 200x100 --margin 2 --spacing 2 part.dxf:4 other.svg:2 --gcode job.nc --dxf nest.dxf
bin/flatsmith post --machine plasma --sheet 300x200 bracket.dxf:2 > job.nc
bin/flatsmith export-samples --dir samples
bin/flatsmith mcp
```

With no part files, `nest` and `post` use the bundled samples. `post` writes G-code to stdout and the report to stderr.

## MCP

`flatsmith mcp` speaks JSON-RPC on stdio with `Content-Length` framing, protocol `2024-11-05`. Tools:

| Tool | Purpose |
| --- | --- |
| `list_samples` | Bundled parts, sizes, holes, default quantities |
| `import_part` | Add a DXF or SVG (`data` is the file text) |
| `set_sheet` | Width, height, margin, spacing, kerf, machine, rotation |
| `run_nest` | Nest imported parts, or the samples with `useSamples: true` |
| `get_report` | Utilization, sheets, cut length, pierces or hits, cycle time |
| `get_remnant` | Remnant polygon for each sheet |
| `export_gcode` | Posted program |
| `export_dxf` | Nested sheets, holes, lead-ins, remnant |

## Layout

```
cmd/flatsmith          serve, nest, post, mcp, export-samples
internal/geom          vectors, arcs, collision, occupancy grid
internal/dxf           DXF reader and writer
internal/svg           SVG flat patterns
internal/heal          contour healing and hole classification
internal/nest          raster placement with exact polygon checks
internal/cam           lead-in, tabs, common-line, kerf offset
internal/punch         turret library and hit assignment
internal/post          laser, plasma, and punch G-code, nest DXF
internal/job           shared request used by CLI, HTTP, MCP, and WASM
internal/mcp           stdio MCP server
public                 web UI embedded in the binary
samples                generated DXF and SVG parts
```

The nest is a raster occupancy search plus an exact overlap and clearance test, then a slide down and left. It is not a full no-fit-polygon implementation. `nest.Verify` rejects any result whose parts overlap or leave the margin.

## WebAssembly

The Go server nests natively. A static host has no Go process, so the same UI can load a wasm build:

```bash
make wasm
```

That writes `public/flatsmith.wasm` and copies `wasm_exec.js`. `npm run build` copies `public/` to `dist/` for a static file host. If `/api/health` returns JSON, the page uses the Go API and does not load wasm.

## Tests

```bash
go test ./...
```

The tests cover DXF and SVG import, contour healing, polygon overlap (including parts that only graze, and parts sitting in a hole), rectangle tiling, true-shape interlocking, lead-in side, micro-tabs, common-line length, kerf offset, punch assignment, G-code dialects, the MCP session, the HTTP API, and a full nest of the bundled parts.
