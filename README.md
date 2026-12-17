# Flatsmith

Flatsmith is an open-source prototype for **true-shape sheet-metal and plate nesting** plus **laser, plasma, and turret-punch CAM**. The nesting engine, DXF/SVG import, toolpaths, and G-code post are a single Go program with no third-party modules. One binary serves the web UI, the CLI, and a stdio MCP server.

Industrial nesting CAM is usually a closed, per-seat product. The open tools that do exist are either browser nesting demos or research solvers, and they stop at a placement. Flatsmith is the piece in between: a small, readable program that imports flat patterns, packs them without overlap, plans a cut or a punch, and posts a program an agent or a script can run.

![Eight sample parts nested on one sheet at 67.8% utilization, with lead-ins, the cut path, telemetry, and ISO G-code](docs/screenshots/nested-sheet-laser.png)

![The same nest in turret-punch mode, with tool hits on the parts and M06 / M12 in the program](docs/screenshots/turret-punch-mode.png)

![Cut playback, zoomed in: lead-ins into holes, the head mid-program, and the posted laser code](docs/screenshots/cut-playback.png)

## Quickstart

Requires Go 1.22 or newer. The module has an empty dependency list.

```bash
go test ./...
go build -o bin/flatsmith ./cmd/flatsmith

bin/flatsmith serve --addr 127.0.0.1:8787
```

Open http://127.0.0.1:8787. Eight industrial parts are already loaded. Press **Run Nest**. Scroll to zoom, drag to pan, and press space to play the cut or the punch hits. **G-code** and **DXF nest** download from the program panel.

```bash
bin/flatsmith nest --sheet 1000x600 --machine laser
bin/flatsmith nest --sheet 200x100 --margin 2 --spacing 2 part.dxf:4 other.svg:2 --gcode job.nc --dxf nest.dxf
bin/flatsmith post --machine plasma --sheet 300x200 bracket.dxf:2 > job.nc
bin/flatsmith export-samples --dir samples
bin/flatsmith mcp
```

With no part files, `nest` and `post` use the bundled samples. `post` writes G-code to stdout and the report to stderr. A quantity is the optional `:N` suffix on a path.

### Sample job

The parts are an L-bracket (qty 6), gusset (4), electrical enclosure panel with grain lock (1), slotted plate (3), irregular flange (2), corner stiffener (6), vent cover (2), and motor mount (2). Twenty-six instances. On the default 1000×600 mm sheet (6 mm margin, 3 mm spacing, 0.2 mm laser kerf) they pack onto **one sheet at 67.8% utilization**: 21,131 mm of cut, 155 pierces, about 6:27 of laser time, and a 44,000 mm² remnant. Turret punch on the same nest reports 3,025 hits, 10 tool changes, and about 18:16. A 1250×2500 mm plate is a field change. At the default 3 mm spacing no two outers share an edge, so common-line length is 0; set spacing to 0 when you want a shared straight edge cut once.

### WebAssembly

`serve` nests in the Go process. A static host has no Go process, so the same UI loads a wasm build when `/api/health` is not the native engine:

```bash
make wasm          # public/flatsmith.wasm and wasm_exec.js
npm run build      # copies public/ to dist/ for a static host
```

### MCP

`flatsmith mcp` speaks JSON-RPC on stdio with `Content-Length` framing, protocol `2024-11-05`.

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

## Architecture

Internal units are millimetres. DXF `$INSUNITS` and SVG `width` / `viewBox` convert inch, centimetre, and metre inputs on the way in.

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

Import covers DXF `LINE`, `ARC`, `CIRCLE`, `LWPOLYLINE` (with bulges), `SPLINE`, and old-style `POLYLINE`, plus SVG paths. Open contours are snapped and bridged, then classified into an outer and holes.

The nester is a raster occupancy search, an exact overlap and clearance test, then a slide down and left. It is a working true-shape packer: concave parts interlock, and a part may sit in another part's hole. It is not a no-fit polygon or a genetic-algorithm solver, and on hard irregular benchmarks a dedicated nester will beat it. `nest.Verify` rebuilds each placement and rejects the result when material overlaps, when a part's bounds leave the margin by more than 0.6 mm, or, when spacing is above 0.4 mm, when two parts are closer than spacing minus 0.75 mm. Touching edges are not overlap.

Laser and plasma planning pierces from the waste side (inside holes, outside profiles), cuts holes before outers, adds micro-tabs on outers, offsets by kerf, and skips a later outer where two profiles share a straight edge. Turret-punch mode assigns round, obround, rectangle, and nibble tools from a small built-in library and counts hits and tool changes. The post writes readable ISO: laser `M03` / `G04` / `M05`, plasma `M07` / `M08` / `M09`, punch `M06` / `M12`, plus a nest DXF and a report (sheets, utilization, cut length, cycle time, remnant).

## License

**MIT OR Apache-2.0.** Use either license. See [LICENSE](LICENSE) and [LICENSE-APACHE](LICENSE-APACHE).

The Go module imports nothing outside the standard library, so the dependency tree contains no GPL, LGPL, or other copyleft code. Output you generate (G-code, DXF, reports) is yours.

## How this compares

Product names below are trademarks of their owners. This is an independent snapshot of the category, not a feature matrix from any vendor, and not an offer. Commercial seats in this class are sold by quote; list prices are rarely published, and quotes around **$8k–$35k per seat** are typical. Confirm the current number, the module list, and the machine posts with the vendor.

| | Flatsmith | SigmaNEST (SigmaTEK) | Lantek | ProNest (Hypertherm) | Radan (Hexagon) | SVGnest | Deepnest / deepnest-next | jagua-rs / sparrow |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| License | MIT OR Apache-2.0 | Proprietary | Proprietary | Proprietary | Proprietary | MIT | Original repo publishes no license. The deepnest-next tree mixes MIT, GPLv3 (`deepnest.js`), and Boost. The 2.0 repo is AGPL-3.0 or a commercial license | jagua-rs is MPL-2.0. sparrow is MIT |
| Price | Free | Quote | Quote | Quote | Quote | Free | Free; AGPL alternative is commercial | Free |
| True-shape nesting | Raster occupancy plus an exact polygon check. Concave parts interlock | Industrial true-shape, multi-sheet, production objectives | Industrial true-shape for cutting and punching | Industrial true-shape for plasma, laser, waterjet, and oxyfuel | Industrial true-shape with sheet-metal CAD | Browser genetic algorithm, orbital NFP, part-in-part, arbitrary bins | NFP via Clipper / Minkowski, genetic search, common-line merge | jagua-rs answers collision queries. sparrow is a strip-packing heuristic on top |
| Lead-in, common-line, remnant | Waste-side lead-in and lead-out, micro-tabs, shared-edge common-line, remnant polygon | Standard cutting prep, common-line, remnants, skeleton | Standard cutting prep, common cutting, remnants | Lead style from process data. Common-line, chain/bridge, and skeleton cut-up sit in an optional pack | Standard cutting and punch prep, remnants | Placement only | Common-line merge of the nest. No lead-in planner or remnant report | Placement only |
| Turret punch | Preview assignment: round, obround, rectangle, nibble. Hits and tool changes | Punch CAM | Punch CAM | Combination punch is an optional reposition interface. Cutting is the product | Punch, profile, and fold CAM | None | None | None |
| G-code posts | Generic Fanuc/ISO laser, plasma, and punch skeletons | OEM post libraries | OEM post libraries | OEM posts plus material and thickness process parameters, including SureCut on Hypertherm machines | OEM posts | None | DXF/SVG of the nest | None |
| CLI / MCP | `serve`, `nest`, `post`, `mcp` | Shop-floor automation and APIs | Shop-floor automation and APIs | Quoting, work orders, machine status | Production data and CAD integration | Browser demo | Desktop app | sparrow CLI and a local browser studio |
| What you are holding | A readable prototype with an overlap check | Production CAM | Production CAM | Production cutting CAM, deepest on plasma process | Production sheet-metal CAM | An SVG nesting demo | A desktop nester. Read the license of the tree you build | A research collision engine and a research nester |

Flatsmith is the one you can vendor into another program without taking on GPL or LGPL. SVGnest is also permissive, and it nests rather than posting code. sparrow is permissive, and jagua-rs is MPL-2.0: you may ship it in a larger work, and files you modify stay under MPL. Deepnest is the one to read twice before linking. The GPLv3 file in the deepnest-next tree, and the AGPL on the 2.0 repository, are the opposite of this repo's dependency rule.

### On the roadmap

These are the gaps that separate this prototype from a shop system:

- OEM posts and a cutting-technology table: power, gas, feed, pierce height, and dwell by material and thickness, for the machines people actually own.
- A stronger search (no-fit polygon or a guided local search) so utilization on hard irregular benchmarks can sit with sparrow, Deepnest, and the commercial nesters.
- A real turret: station map, auto-index, clamp dead zones, forming tools, and hit order for a specific press. Today the punch page is an assignment preview.
- Common-line detection only fires when two outer edges already lie within 0.35 mm and overlap by at least 8 mm. It will not pull parts together to create a common cut.
- Quoting, inventory, bend and unfold, multi-grade stock, and bevel, drill, or mill cycles.

`go test ./...` covers DXF and SVG import, contour healing, polygon overlap (grazing contacts, and a part sitting in a hole), rectangle tiling, true-shape interlocking, lead-in side, micro-tabs, common-line length, kerf offset, punch assignment, G-code dialects, the MCP session, the HTTP API, and a full nest of the bundled parts.
