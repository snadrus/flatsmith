"use strict";

const COLORS = ["#d5e2b8", "#e4c98a", "#9fd0cb", "#e0b8a4", "#c3cdee", "#ddd68a", "#d7b0d0", "#a9cba2"];

const state = {
  engine: "go",
  machine: "laser",
  parts: [],
  result: null,
  sheet: 0,
  hover: null,
};

const view = { cx: 500, cy: 300, scale: 0.6 };
const play = { on: false, cursor: 0, stamp: 0, raf: 0 };

const canvas = document.getElementById("view");
const ctx = canvas.getContext("2d");
const $ = (id) => document.getElementById(id);

function num(id) {
  const n = Number($(id).value);
  return Number.isFinite(n) ? n : 0;
}

function setBanner(msg) {
  const el = $("banner");
  if (!msg) {
    el.hidden = true;
    el.textContent = "";
    return;
  }
  el.hidden = false;
  el.textContent = msg;
}

function setStatus(msg) {
  $("status").textContent = msg;
}

async function boot() {
  state.engine = await detectEngine();
  try {
    const samples = state.engine === "go"
      ? await getJSON("/api/samples")
      : parseDispatch(flatsmithDispatch("samples", ""));
    if (!Array.isArray(samples)) {
      throw new Error(samples && samples.error ? samples.error : "sample list was empty");
    }
    state.parts = samples.map((s) => ({
      name: s.name,
      format: s.format,
      data: s.data,
      qty: s.qty,
      lock: false,
      grain: !!s.grain,
      note: s.note,
      area: s.area,
      holes: s.holes,
      rings: s.rings || [],
      sample: true,
    }));
    renderParts();
    setStatus(state.parts.length + " parts · " + state.engine);
    $("hud").textContent = "Scroll to zoom · drag to pan · space plays the cut";
    resize();
    fit();
  } catch (err) {
    setBanner(err.message || String(err));
    setStatus("parts failed to load");
  }
}

async function detectEngine() {
  try {
    const r = await fetch("/api/health", { headers: { Accept: "application/json" } });
    const ct = r.headers.get("content-type") || "";
    if (r.ok && ct.indexOf("json") !== -1) {
      const j = await r.json();
      if (j && j.ok === true && j.engine === "go") return "go";
    }
  } catch (e) { /* static host */ }
  await loadScript("wasm_exec.js");
  const go = new Go();
  const resp = await fetch("flatsmith.wasm");
  if (!resp.ok) throw new Error("flatsmith.wasm did not load");
  const wasm = await WebAssembly.instantiate(await resp.arrayBuffer(), go.importObject);
  go.run(wasm.instance);
  if (typeof flatsmithDispatch !== "function") throw new Error("wasm engine did not start");
  return "wasm";
}

function loadScript(src) {
  return new Promise((resolve, reject) => {
    const s = document.createElement("script");
    s.src = src;
    s.onload = () => resolve();
    s.onerror = () => reject(new Error("failed to load " + src));
    document.head.appendChild(s);
  });
}

async function getJSON(url, body) {
  const r = await fetch(url, body == null ? undefined : {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const text = await r.text();
  let data;
  try { data = JSON.parse(text); } catch (e) { throw new Error(text.slice(0, 180) || r.statusText); }
  if (!r.ok || (data && data.error)) throw new Error((data && data.error) || r.statusText);
  return data;
}

function parseDispatch(raw) {
  const data = JSON.parse(raw);
  if (data && data.error && !Array.isArray(data)) throw new Error(data.error);
  return data;
}

function renderParts() {
  const list = $("parts");
  list.textContent = "";
  state.parts.forEach((part, i) => {
    const li = document.createElement("li");
    li.className = "part";
    li.dataset.index = String(i);
    const thumb = document.createElement("canvas");
    drawThumb(thumb, part.rings, COLORS[i % COLORS.length]);
    const name = document.createElement("div");
    name.className = "name";
    name.textContent = part.name;
    name.title = part.note || "";
    const note = document.createElement("div");
    note.className = "note";
    note.textContent = part.note || (part.holes + " holes · " + Math.round(part.area) + " mm²");
    const row = document.createElement("div");
    row.className = "row";
    const qty = document.createElement("input");
    qty.type = "number";
    qty.min = "0";
    qty.max = "400";
    qty.value = String(part.qty);
    qty.setAttribute("aria-label", "Quantity for " + part.name);
    qty.addEventListener("change", () => {
      part.qty = clamp(Math.round(Number(qty.value) || 0), 0, 400);
      qty.value = String(part.qty);
    });
    const lock = labeledCheck("Lock", part.lock, (on) => { part.lock = on; });
    const grain = labeledCheck("Grain", part.grain, (on) => { part.grain = on; });
    const del = document.createElement("button");
    del.type = "button";
    del.className = "x";
    del.textContent = "×";
    del.setAttribute("aria-label", "Remove " + part.name);
    del.addEventListener("click", () => {
      state.parts.splice(i, 1);
      renderParts();
    });
    row.append(qty, lock, grain, del);
    li.append(thumb, name, note, row);
    li.addEventListener("mouseenter", () => { state.hover = part.name; draw(); });
    list.appendChild(li);
  });
}

function labeledCheck(text, on, fn) {
  const label = document.createElement("label");
  label.className = "check";
  const input = document.createElement("input");
  input.type = "checkbox";
  input.checked = on;
  input.addEventListener("change", () => fn(input.checked));
  label.append(input, document.createTextNode(text));
  return label;
}

function drawThumb(canvas, rings, color) {
  const w = 34, h = 28, dpr = 2;
  canvas.width = w * dpr;
  canvas.height = h * dpr;
  canvas.style.width = w + "px";
  canvas.style.height = h + "px";
  const g = canvas.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.clearRect(0, 0, w, h);
  const box = bounds(rings);
  if (!box) return;
  const sc = Math.min((w - 8) / (box.w || 1), (h - 8) / (box.h || 1));
  g.translate(4, h - 4);
  g.scale(sc, -sc);
  g.translate(-box.minX, -box.minY);
  traceRings(g, rings);
  g.fillStyle = color;
  g.fill("evenodd");
}

function bounds(rings) {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const ring of rings || []) {
    for (const p of ring.pts || []) {
      minX = Math.min(minX, p.x);
      minY = Math.min(minY, p.y);
      maxX = Math.max(maxX, p.x);
      maxY = Math.max(maxY, p.y);
    }
  }
  if (!isFinite(minX)) return null;
  return { minX, minY, w: Math.max(0.001, maxX - minX), h: Math.max(0.001, maxY - minY) };
}

function traceRings(g, rings) {
  g.beginPath();
  for (const ring of rings || []) {
    const pts = ring.pts || [];
    if (pts.length < 2) continue;
    g.moveTo(pts[0].x, pts[0].y);
    for (let i = 1; i < pts.length; i++) g.lineTo(pts[i].x, pts[i].y);
    g.closePath();
  }
}

function clamp(n, a, b) { return Math.max(a, Math.min(b, n)); }

function accent() {
  return getComputedStyle(document.documentElement).getPropertyValue("--accent").trim() || "#d6ff3c";
}

function machinePreset(machine) {
  state.machine = machine;
  document.querySelectorAll("[data-machine]").forEach((btn) => {
    btn.classList.toggle("on", btn.dataset.machine === machine);
  });
  if (machine === "laser") { $("kerf").value = "0.2"; $("spacing").value = "3"; }
  if (machine === "plasma") { $("kerf").value = "1.6"; $("spacing").value = "4"; }
  if (machine === "punch") { $("kerf").value = "0"; $("spacing").value = "3"; $("showHits").checked = true; }
  document.documentElement.style.setProperty("--accent", machine === "plasma" ? "#ff7a3c" : machine === "punch" ? "#8fd4ff" : "#d6ff3c");
  document.documentElement.style.setProperty("--ink", machine === "punch" ? "#07141c" : "#17200a");
}

async function runNest() {
  const parts = state.parts.filter((p) => p.qty > 0);
  if (!parts.length) {
    setBanner("Set a quantity on at least one part.");
    return;
  }
  setBanner("");
  $("run").disabled = true;
  $("run").textContent = "Nesting…";
  stopPlay();
  const body = {
    sheetW: num("sheetW"),
    sheetH: num("sheetH"),
    margin: num("margin"),
    spacing: num("spacing"),
    kerf: num("kerf"),
    rotation: $("rotation").value,
    machine: state.machine,
    leadIn: num("leadIn"),
    leadOut: num("leadOut"),
    tabCount: Math.round(num("tabCount")),
    tabWidth: num("tabWidth"),
    commonLine: $("commonLine").checked,
    includeDXF: true,
    useSamples: false,
    parts: parts.map((p) => ({
      name: p.name, qty: p.qty, lock: !!p.lock, grain: !!p.grain, format: p.format, data: p.data,
    })),
  };
  try {
    const res = state.engine === "go"
      ? await getJSON("/api/nest", body)
      : parseDispatch(flatsmithDispatch("nest", JSON.stringify(body)));
    state.result = res;
    state.sheet = 0;
    play.cursor = 0;
    renderResult();
    fit();
    const pct = (res.utilization * 100).toFixed(1);
    setStatus(res.sheetCount + " sheet" + (res.sheetCount === 1 ? "" : "s") + " · " + pct + "% · " + res.machine);
  } catch (err) {
    setBanner(err.message || String(err));
  } finally {
    $("run").disabled = false;
    $("run").textContent = "Run Nest";
  }
}

function renderResult() {
  const res = state.result;
  const pct = res ? res.utilization * 100 : 0;
  $("tUtil").textContent = res ? pct.toFixed(1) + "%" : "—";
  $("bar").style.setProperty("--w", Math.max(0, Math.min(100, pct)) + "%");
  $("tSheets").textContent = res ? String(res.sheetCount) : "—";
  const punch = res && res.machine === "punch";
  $("tCutLabel").textContent = punch ? "Hits" : "Cut length";
  $("tPierceLabel").textContent = punch ? "Tool changes" : "Pierces";
  $("tCut").textContent = !res ? "—" : punch ? String(res.hitCount) : Math.round(res.cutLength).toLocaleString("en-US") + " mm";
  $("tPierce").textContent = !res ? "—" : punch ? String(res.toolChanges) : String(res.pierceCount);
  $("tCycle").textContent = res ? clock(res.cycleSec) : "—";
  $("tRem").textContent = res ? Math.round(res.remnantArea).toLocaleString("en-US") + " mm²" : "—";
  $("gcode").textContent = res && res.gcode ? res.gcode : "Run a nest to post a program.";
  $("saveGc").disabled = !(res && res.gcode);
  $("saveDxf").disabled = !(res && res.dxf);
  drawSheetButtons();
  if (res && res.warnings && res.warnings.length) setBanner(res.warnings[0]);
}

function clock(sec) {
  const s = Math.max(0, Math.round(sec));
  return Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
}

function drawSheetButtons() {
  let host = $("sheets");
  if (!host) {
    host = document.createElement("div");
    host.id = "sheets";
    host.className = "sheets";
    $("status").insertAdjacentElement("afterend", host);
  }
  host.textContent = "";
  const sheets = (state.result && state.result.sheets) || [];
  if (sheets.length < 2) return;
  sheets.forEach((sh, i) => {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = "Sheet " + sh.index;
    b.className = i === state.sheet ? "on" : "";
    b.addEventListener("click", () => {
      state.sheet = i;
      play.cursor = 0;
      drawSheetButtons();
      fit();
    });
    host.appendChild(b);
  });
}

function currentSheet() {
  const sheets = state.result && state.result.sheets;
  if (!sheets || !sheets.length) return null;
  return sheets[Math.min(state.sheet, sheets.length - 1)];
}

function resize() {
  const rect = canvas.getBoundingClientRect();
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.max(1, Math.round(rect.width * dpr));
  canvas.height = Math.max(1, Math.round(rect.height * dpr));
  draw();
}

function dpr() {
  const rect = canvas.getBoundingClientRect();
  return rect.width > 0 ? canvas.width / rect.width : 1;
}

function project(x, y) {
  const k = dpr();
  return {
    x: (x - view.cx) * view.scale * k + canvas.width / 2,
    y: canvas.height / 2 - (y - view.cy) * view.scale * k,
  };
}

function screenToWorld(cssX, cssY) {
  const k = dpr();
  const px = cssX * k;
  const py = cssY * k;
  return {
    x: (px - canvas.width / 2) / (view.scale * k) + view.cx,
    y: (canvas.height / 2 - py) / (view.scale * k) + view.cy,
  };
}

function fit() {
  const sheet = currentSheet();
  const w = sheet ? sheet.width : num("sheetW");
  const h = sheet ? sheet.height : num("sheetH");
  const rect = canvas.getBoundingClientRect();
  if (rect.width < 20 || rect.height < 20 || w <= 0 || h <= 0) return;
  view.cx = w / 2;
  view.cy = h / 2;
  view.scale = Math.min(rect.width / w, rect.height / h) * 0.9;
  draw();
}

function zoomAt(cssX, cssY, factor) {
  const before = screenToWorld(cssX, cssY);
  view.scale = clamp(view.scale * factor, 0.04, 40);
  const after = screenToWorld(cssX, cssY);
  view.cx += before.x - after.x;
  view.cy += before.y - after.y;
  draw();
}

function draw() {
  const k = dpr();
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  ctx.fillStyle = "#0e120b";
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  const sheet = currentSheet();
  const sw = sheet ? sheet.width : num("sheetW");
  const sh = sheet ? sheet.height : num("sheetH");
  drawSheet(sw, sh);
  if ($("showRemnant").checked && sheet && sheet.remnant && sheet.remnant.length >= 3) {
    ctx.beginPath();
    moveWorld(sheet.remnant[0].x, sheet.remnant[0].y);
    for (let i = 1; i < sheet.remnant.length; i++) lineWorld(sheet.remnant[i].x, sheet.remnant[i].y);
    ctx.closePath();
    ctx.fillStyle = "rgba(214, 176, 106, 0.22)";
    ctx.fill();
  }
  if (sheet) {
    for (const part of sheet.parts) drawPart(part, part.name === state.hover);
    if ($("showKerf").checked && num("kerf") > 0) drawKerf(sheet, num("kerf"));
    if (state.machine !== "punch" && ($("showPath").checked || $("showLeads").checked || play.on)) drawToolpath(sheet);
    if ((state.machine === "punch" || $("showHits").checked) && sheet.hits && sheet.hits.length) drawHits(sheet);
  } else {
    const p = project(sw / 2, sh / 2);
    ctx.fillStyle = "#8e987f";
    ctx.font = (14 * k) + "px sans-serif";
    ctx.textAlign = "center";
    ctx.fillText("Parts are loaded. Run Nest.", p.x, p.y);
  }
}

function drawSheet(w, h) {
  const a = project(0, 0);
  const b = project(w, h);
  ctx.fillStyle = "#242b1d";
  ctx.fillRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
  ctx.strokeStyle = accent();
  ctx.lineWidth = 1.5;
  ctx.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
  const m = num("margin");
  if (m > 0 && w > 2 * m && h > 2 * m) {
    const c = project(m, m);
    const d = project(w - m, h - m);
    ctx.setLineDash([4, 4]);
    ctx.strokeStyle = "rgba(214,255,60,0.35)";
    ctx.strokeRect(Math.min(c.x, d.x), Math.min(c.y, d.y), Math.abs(d.x - c.x), Math.abs(d.y - c.y));
    ctx.setLineDash([]);
  }
}

function moveWorld(x, y) {
  const p = project(x, y);
  ctx.moveTo(p.x, p.y);
}
function lineWorld(x, y) {
  const p = project(x, y);
  ctx.lineTo(p.x, p.y);
}

function drawPart(part, hot) {
  ctx.beginPath();
  for (const ring of part.rings || []) {
    const pts = ring.pts || [];
    if (pts.length < 2) continue;
    moveWorld(pts[0].x, pts[0].y);
    for (let i = 1; i < pts.length; i++) lineWorld(pts[i].x, pts[i].y);
    ctx.closePath();
  }
  ctx.fillStyle = COLORS[(part.color || 0) % COLORS.length];
  ctx.globalAlpha = hot ? 1 : 0.92;
  ctx.fill("evenodd");
  ctx.globalAlpha = 1;
  ctx.lineWidth = hot ? 2.5 : 1;
  ctx.strokeStyle = hot ? "#f4ffe0" : "rgba(14,18,11,0.65)";
  ctx.stroke();
  if (hot) {
    const c = centroid(part.rings);
    if (c) {
      const p = project(c.x, c.y);
      ctx.font = (12 * dpr()) + "px sans-serif";
      ctx.fillStyle = "#12160e";
      ctx.textAlign = "center";
      ctx.fillText(part.name + "  " + Math.round(part.rotation) + "°", p.x, p.y);
    }
  }
}

function centroid(rings) {
  const outer = (rings || []).find((r) => !r.hole && r.pts && r.pts.length);
  if (!outer) return null;
  let x = 0, y = 0;
  for (const p of outer.pts) { x += p.x; y += p.y; }
  return { x: x / outer.pts.length, y: y / outer.pts.length };
}

function drawKerf(sheet, kerf) {
  ctx.save();
  ctx.lineWidth = Math.max(1, kerf * view.scale * dpr());
  ctx.strokeStyle = "rgba(214,255,60,0.45)";
  ctx.lineJoin = "round";
  for (const part of sheet.parts) {
    for (const ring of part.rings || []) {
      const pts = ring.pts || [];
      if (pts.length < 2) continue;
      ctx.beginPath();
      moveWorld(pts[0].x, pts[0].y);
      for (let i = 1; i < pts.length; i++) lineWorld(pts[i].x, pts[i].y);
      ctx.closePath();
      ctx.stroke();
    }
  }
  ctx.restore();
}

function moveLen(m) {
  if (m.arc && m.r > 0) {
    const a0 = Math.atan2(m.y1 - m.cy, m.x1 - m.cx);
    let d = Math.atan2(m.y2 - m.cy, m.x2 - m.cx) - a0;
    if (m.cw) { if (d > 0) d -= Math.PI * 2; }
    else if (d < 0) d += Math.PI * 2;
    if (Math.abs(d) < 1e-4 && Math.hypot(m.x2 - m.x1, m.y2 - m.y1) < 1e-3) d = Math.PI * 2;
    return Math.abs(d) * m.r;
  }
  return Math.hypot(m.x2 - m.x1, m.y2 - m.y1);
}

function isFeed(m) {
  return m.kind === "leadin" || m.kind === "cut" || m.kind === "leadout";
}

function drawToolpath(sheet) {
  const moves = sheet.moves || [];
  let walked = 0;
  const limit = play.on ? play.cursor : Infinity;
  const showAll = $("showPath").checked && !play.on;
  moves.forEach((m) => {
    const len = moveLen(m);
    const feed = isFeed(m);
    if (m.kind === "leadin" || m.kind === "leadout") {
      if (!$("showLeads").checked && !play.on) return;
    } else if (m.kind === "rapid" || m.kind === "tab" || m.kind === "common") {
      if (!showAll && !play.on) return;
    } else if (!$("showPath").checked && !play.on) {
      return;
    }
    let frac = 1;
    if (play.on && feed) {
      if (walked >= limit) return;
      frac = Math.min(1, (limit - walked) / (len || 1));
    } else if (play.on && !feed) {
      if (walked >= limit) return;
    }
    strokeMove(m, frac);
    if (feed) walked += len;
    if (m.pierce && (showAll || play.on) && frac >= 1) {
      const p = project(m.x1, m.y1);
      ctx.beginPath();
      ctx.arc(p.x, p.y, 3, 0, Math.PI * 2);
      ctx.fillStyle = accent();
      ctx.fill();
    }
  });
}

function strokeMove(m, frac) {
  const pts = sampleMove(m, frac);
  if (pts.length < 2) return;
  ctx.beginPath();
  moveWorld(pts[0].x, pts[0].y);
  for (let i = 1; i < pts.length; i++) lineWorld(pts[i].x, pts[i].y);
  if (m.kind === "common" || m.common) {
    ctx.setLineDash([6, 4]);
    ctx.strokeStyle = "#e6c36a";
  } else if (m.kind === "rapid" || m.kind === "tab") {
    ctx.setLineDash([2, 4]);
    ctx.strokeStyle = "rgba(232,238,221,0.35)";
  } else if (m.kind === "leadin" || m.kind === "leadout") {
    ctx.setLineDash([]);
    ctx.strokeStyle = accent();
  } else {
    ctx.setLineDash([]);
    ctx.strokeStyle = accent();
  }
  ctx.lineWidth = m.kind === "cut" ? 1.4 : 1.6;
  ctx.stroke();
  ctx.setLineDash([]);
  if (frac < 1) {
    const last = pts[pts.length - 1];
    const p = project(last.x, last.y);
    ctx.beginPath();
    ctx.arc(p.x, p.y, 5, 0, Math.PI * 2);
    ctx.fillStyle = "#ffffff";
    ctx.fill();
  }
}

function sampleMove(m, frac) {
  const n = m.arc ? 24 : 1;
  if (!m.arc || !(m.r > 0)) {
    return [
      { x: m.x1, y: m.y1 },
      { x: m.x1 + (m.x2 - m.x1) * frac, y: m.y1 + (m.y2 - m.y1) * frac },
    ];
  }
  const a0 = Math.atan2(m.y1 - m.cy, m.x1 - m.cx);
  let d = Math.atan2(m.y2 - m.cy, m.x2 - m.cx) - a0;
  if (m.cw) { if (d > 0) d -= Math.PI * 2; }
  else if (d < 0) d += Math.PI * 2;
  if (Math.abs(d) < 1e-4 && Math.hypot(m.x2 - m.x1, m.y2 - m.y1) < 1e-3) d = m.cw ? -Math.PI * 2 : Math.PI * 2;
  const steps = Math.max(2, Math.round(n * frac));
  const pts = [];
  for (let i = 0; i <= steps; i++) {
    const a = a0 + d * frac * (i / steps);
    pts.push({ x: m.cx + m.r * Math.cos(a), y: m.cy + m.r * Math.sin(a) });
  }
  return pts;
}

function drawHits(sheet) {
  const hits = sheet.hits || [];
  const shown = play.on ? Math.floor(play.cursor) : hits.length;
  hits.forEach((h, i) => {
    if (i >= shown) return;
    const p = project(h.x, h.y);
    const rw = Math.max(2, (h.w || 4) * view.scale * dpr() / 2);
    const rh = Math.max(2, (h.h || h.w || 4) * view.scale * dpr() / 2);
    ctx.save();
    ctx.translate(p.x, p.y);
    ctx.rotate(-(h.angle || 0) * Math.PI / 180);
    ctx.strokeStyle = i === shown - 1 && play.on ? "#ffffff" : "#8fd4ff";
    ctx.lineWidth = 1.4;
    ctx.beginPath();
    if (h.shape === "rect") {
      ctx.strokeRect(-rw, -rh, rw * 2, rh * 2);
    } else if (h.shape === "obround") {
      ctx.ellipse(0, 0, rw, rh, 0, 0, Math.PI * 2);
      ctx.stroke();
    } else {
      ctx.arc(0, 0, rw, 0, Math.PI * 2);
      ctx.stroke();
    }
    ctx.restore();
  });
}

function feedLength(sheet) {
  let n = 0;
  for (const m of sheet.moves || []) if (isFeed(m)) n += moveLen(m);
  return n;
}

function hitTest(pt) {
  const sheet = currentSheet();
  if (!sheet) return null;
  let best = null;
  for (const part of sheet.parts) {
    if (!insideOuter(pt, part.rings)) continue;
    if (!best || part.area < best.area) best = part;
  }
  return best;
}

function insideOuter(pt, rings) {
  let n = 0;
  for (const ring of rings || []) {
    if (ring.hole) continue;
    const p = ring.pts || [];
    for (let i = 0, j = p.length - 1; i < p.length; j = i++) {
      const a = p[j], b = p[i];
      if ((a.y > pt.y) !== (b.y > pt.y)) {
        const x = a.x + (pt.y - a.y) * (b.x - a.x) / (b.y - a.y);
        if (pt.x < x) n++;
      }
    }
  }
  return n % 2 === 1;
}

function stopPlay() {
  play.on = false;
  cancelAnimationFrame(play.raf);
  $("play").textContent = "Play";
}

function togglePlay() {
  if (!state.result) return;
  play.on = !play.on;
  $("play").textContent = play.on ? "Pause" : "Play";
  play.stamp = performance.now();
  if (play.on) play.raf = requestAnimationFrame(tick);
  else cancelAnimationFrame(play.raf);
}

function tick(now) {
  if (!play.on) return;
  const dt = Math.min(0.05, (now - play.stamp) / 1000);
  play.stamp = now;
  const sheet = currentSheet();
  if (!sheet) { stopPlay(); return; }
  if (state.machine === "punch") {
    const n = (sheet.hits || []).length || 1;
    play.cursor += dt * Math.max(80, num("speed") / 12);
    if (play.cursor >= n + 1) play.cursor = 0;
  } else {
    const len = feedLength(sheet) || 1;
    play.cursor += dt * num("speed");
    if (play.cursor >= len) play.cursor = 0;
  }
  draw();
  play.raf = requestAnimationFrame(tick);
}

function download(name, text, mime) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([text], { type: mime }));
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

async function onFiles(files) {
  for (const file of files) {
    if (file.size > 4 * 1024 * 1024) {
      setBanner(file.name + " is larger than 4 MB");
      continue;
    }
    const data = await file.text();
    const format = /\.svg$/i.test(file.name) || data.indexOf("<svg") !== -1 ? "svg" : "dxf";
    const name = file.name.replace(/\.(dxf|svg)$/i, "");
    try {
      const prev = state.engine === "go"
        ? await getJSON("/api/import", { name, format, data })
        : parseDispatch(flatsmithDispatch("import", JSON.stringify({ name, format, data })));
      state.parts.push({
        name: prev.name || name,
        format: prev.format || format,
        data,
        qty: 1,
        lock: false,
        grain: false,
        note: Math.round(prev.width) + "×" + Math.round(prev.height) + " mm · " + prev.holes + " holes",
        area: prev.area,
        holes: prev.holes,
        rings: prev.rings || [],
        sample: false,
      });
    } catch (err) {
      setBanner(file.name + ": " + (err.message || err));
    }
  }
  renderParts();
}

function highlightRow(name) {
  document.querySelectorAll(".part").forEach((el) => {
    const i = Number(el.dataset.index);
    const part = state.parts[i];
    el.classList.toggle("hot", !!(name && part && part.name === name));
  });
}

document.querySelectorAll("[data-machine]").forEach((btn) => {
  btn.addEventListener("click", () => machinePreset(btn.dataset.machine));
});
$("run").addEventListener("click", runNest);
$("fit").addEventListener("click", fit);
$("zoomIn").addEventListener("click", () => zoomAt(canvas.getBoundingClientRect().width / 2, canvas.getBoundingClientRect().height / 2, 1.2));
$("zoomOut").addEventListener("click", () => zoomAt(canvas.getBoundingClientRect().width / 2, canvas.getBoundingClientRect().height / 2, 1 / 1.2));
$("play").addEventListener("click", togglePlay);
["showKerf", "showLeads", "showPath", "showHits", "showRemnant"].forEach((id) => {
  $(id).addEventListener("change", draw);
});
$("file").addEventListener("change", (e) => {
  const files = Array.from(e.target.files || []);
  e.target.value = "";
  onFiles(files);
});
$("saveGc").addEventListener("click", () => {
  if (state.result && state.result.gcode) download("flatsmith.nc", state.result.gcode, "text/plain");
});
$("saveDxf").addEventListener("click", () => {
  if (state.result && state.result.dxf) download("flatsmith-nest.dxf", state.result.dxf, "application/dxf");
});

canvas.addEventListener("wheel", (e) => {
  e.preventDefault();
  zoomAt(e.offsetX, e.offsetY, e.deltaY < 0 ? 1.12 : 1 / 1.12);
}, { passive: false });

let drag = null;
canvas.addEventListener("pointerdown", (e) => {
  if (e.button !== 0) return;
  drag = { x: e.offsetX, y: e.offsetY, cx: view.cx, cy: view.cy, moved: false };
  canvas.setPointerCapture(e.pointerId);
});
canvas.addEventListener("pointermove", (e) => {
  if (drag) {
    if (Math.hypot(e.offsetX - drag.x, e.offsetY - drag.y) > 3) drag.moved = true;
    view.cx = drag.cx - (e.offsetX - drag.x) / view.scale;
    view.cy = drag.cy + (e.offsetY - drag.y) / view.scale;
    draw();
    return;
  }
  const hit = hitTest(screenToWorld(e.offsetX, e.offsetY));
  const name = hit ? hit.name : "";
  if (name !== (state.hover || "")) {
    state.hover = name;
    highlightRow(name);
    const hud = $("hud");
    hud.textContent = hit
      ? hit.name + "  ·  " + Math.round(hit.rotation) + "°  ·  " + Math.round(hit.area) + " mm²"
      : "";
    draw();
  }
});
canvas.addEventListener("pointerup", () => { drag = null; });
canvas.addEventListener("pointerleave", () => {
  if (drag) return;
  state.hover = "";
  highlightRow("");
  $("hud").textContent = "Scroll to zoom · drag to pan · space plays the cut";
});

window.addEventListener("keydown", (e) => {
  if (e.target.matches("input, textarea, select")) return;
  if (e.code === "Space") { e.preventDefault(); togglePlay(); }
  if (e.key === "f" || e.key === "F") fit();
});

window.addEventListener("resize", resize);
if (typeof ResizeObserver !== "undefined") new ResizeObserver(resize).observe(canvas);

boot();
