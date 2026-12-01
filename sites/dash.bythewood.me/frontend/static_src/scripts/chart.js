// The daily chart a market card opens into. It reads /api/chart, draws a year
// of closes with the explained moves marked on it, and refetches every few
// minutes while it's open so a new spike shows up without a reload.

const NS = "http://www.w3.org/2000/svg";
const REFRESH_MS = 5 * 60 * 1000;
const RANGES = { "3M": 63, "6M": 126, "1Y": 1e9 };

const nyDay = new Intl.DateTimeFormat("en-CA", { timeZone: "America/New_York", year: "numeric", month: "2-digit", day: "2-digit" });
const dayName = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", weekday: "short", month: "short", day: "numeric" });
const monthName = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", month: "short" });
const clock = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", hour: "numeric", minute: "2-digit" });

let view = null;
let key = null;
let range = "1Y";
let sel = null;
let hover = null;
let fetchedAt = 0;
let loading = false;
let lastFocus = null;

const root = document.createElement("div");
root.className = "ch-overlay";
root.hidden = true;
root.innerHTML = `
<section class="ch-sheet" role="dialog" aria-modal="true" aria-labelledby="ch-title">
  <div class="bracket tl"></div><div class="bracket tr"></div><div class="bracket bl"></div><div class="bracket br"></div>
  <header class="ch-head">
    <div class="ch-who"><span class="ch-lab" data-ch-sym></span><h2 id="ch-title" data-ch-label></h2></div>
    <div class="ch-px"><span class="ch-big" data-ch-price></span><span class="ch-mv" data-ch-move></span></div>
    <div class="ch-head-r">
      <div class="ch-seg" role="group" aria-label="Range">
        <button type="button" data-ch-range="3M" aria-pressed="false">3M</button>
        <button type="button" data-ch-range="6M" aria-pressed="false">6M</button>
        <button type="button" data-ch-range="1Y" aria-pressed="true">1Y</button>
      </div>
      <button class="ch-x" type="button" aria-label="Close" data-ch-close>&times;</button>
    </div>
  </header>
  <div class="ch-main">
    <div class="ch-chartbox">
      <div class="ch-legend" data-ch-legend><span><i></i>BIG DAY, 1.5% OR MORE</span><span><i class="sp"></i>SPIKE, HALF A PERCENT INSIDE HALF AN HOUR</span></div>
      <svg class="ch-chart" role="img" aria-label="Daily closes with market moves marked"></svg>
      <div class="ch-tip" hidden></div>
      <p class="ch-msg" hidden></p>
    </div>
    <aside class="ch-movebox">
      <header><span class="ch-lab">WHY IT MOVED</span><span class="ch-lab"><b data-ch-count>0</b> MOVES</span></header>
      <ul class="ch-moves" data-ch-moves></ul>
    </aside>
  </div>
  <p class="ch-foot">Moves are read off the S&amp;P 500 and explained from the news, the president's posts and the White House, then a web search when those don't say. A line only names what its sources do, and a move the news can't explain says so. None of this is advice.</p>
</section>`;
document.body.append(root);

const $ = (s) => root.querySelector(s);
const svg = $(".ch-chart");
const box = $(".ch-chartbox");
const tip = $(".ch-tip");

const fmt = (x) => x.toLocaleString("en-US", { minimumFractionDigits: view?.decimals ?? 2, maximumFractionDigits: view?.decimals ?? 2 });
const signed = (p) => (p >= 0 ? "+" : "−") + Math.abs(p).toFixed(2) + "%";
const dirOf = (p) => (p >= 0 ? "up" : "down");

function el(tag, attrs, parent) {
  const e = document.createElementNS(NS, tag);
  for (const k in attrs) e.setAttribute(k, attrs[k]);
  if (parent) parent.append(e);
  return e;
}

function niceStep(span, n) {
  const raw = span / n;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const f = raw / mag;
  return (f < 1.5 ? 1 : f < 3 ? 2 : f < 7 ? 5 : 10) * mag;
}

function shown() {
  const pts = view.points.slice(-RANGES[range]);
  const first = pts[0].day;
  return { pts, moves: view.moves.filter((m) => m.day >= first) };
}

function moveLabel(m) {
  if (m.kind === "day") return "CLOSE";
  return `${clock.format(new Date(m.start * 1000))} TO ${clock.format(new Date(m.end * 1000))} ET${m.symbol === "ES=F" ? ", FUTURES" : ""}`;
}

function stateLine(m) {
  if (m.state === "pending") return m.text ? "STILL LOOKING, MORE NEWS MAY TIE IT DOWN" : "LOOKING INTO IT";
  if (m.state === "unclear") return "NO CLEAR CAUSE IN THE NEWS";
  if (m.state === "partial") return "LIKELY, THE SOURCES DON'T TIE IT TO THE MOVE";
  return "";
}

function render() {
  if (!view || !view.points.length) return;
  hover = null;
  const { pts, moves } = shown();
  const W = Math.max(320, box.clientWidth - 22);
  const H = Math.round(Math.min(440, Math.max(260, W * 0.5)));
  const L = 6, R = 62, T = 12, B = 24;
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("height", H);
  svg.textContent = "";

  const lo = Math.min(...pts.map((p) => p.c)), hi = Math.max(...pts.map((p) => p.c));
  const pad = (hi - lo) * 0.06 || hi * 0.01;
  const y0 = lo - pad, y1 = hi + pad;
  const x = (i) => L + (i / Math.max(1, pts.length - 1)) * (W - L - R);
  const y = (v) => T + (1 - (v - y0) / (y1 - y0)) * (H - T - B);

  const step = niceStep(y1 - y0, 5);
  for (let v = Math.ceil(y0 / step) * step; v <= y1; v += step) {
    el("line", { class: "grid", x1: L, x2: W - R, y1: y(v), y2: y(v) }, svg);
    el("text", { class: "tick", x: W - R + 6, y: y(v) + 3.5 }, svg).textContent = fmt(v).replace(/\.\d+$/, "");
  }
  let lastMonth = "";
  pts.forEach((p, i) => {
    const m = monthName.format(new Date(p.t * 1000));
    if (m !== lastMonth) {
      if (lastMonth) el("text", { class: "tick", x: x(i), y: H - 6, "text-anchor": "middle" }, svg).textContent = m.toUpperCase();
      lastMonth = m;
    }
  });

  const line = pts.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(p.c).toFixed(1)}`).join("");
  el("path", { class: "area", d: `${line}L${x(pts.length - 1)},${H - B}L${x(0)},${H - B}Z` }, svg);
  el("path", { class: "line", d: line }, svg);

  const cross = el("line", { class: "cross", x1: 0, x2: 0, y1: T, y2: H - B, visibility: "hidden" }, svg);

  const index = new Map(pts.map((p, i) => [p.day, i]));
  for (const m of moves) {
    const i = index.get(m.day);
    if (i == null) continue;
    const cls = `mk ${m.pct >= 0 ? "up" : "dn"}${m.state === "pending" ? " wait" : ""}${sel === m.id ? " on" : ""}`;
    const g = el("g", { class: cls, tabindex: 0, role: "button", "aria-label": `${dayName.format(new Date(m.end * 1000))} ${signed(m.pct)}` }, svg);
    const cx = x(i);
    if (m.kind === "day") {
      el("circle", { cx, cy: y(pts[i].c), r: 4.5 }, g);
    } else {
      const cy = y(pts[i].c) + (m.pct >= 0 ? -12 : 12);
      el("rect", { x: cx - 3.5, y: cy - 3.5, width: 7, height: 7, transform: `rotate(45 ${cx} ${cy})` }, g);
    }
    g.addEventListener("click", () => select(m.id, true));
    g.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        select(m.id, true);
      }
    });
    g.addEventListener("pointerenter", () => showTip(m, cx, y(pts[i].c), W));
    g.addEventListener("pointerleave", () => (tip.hidden = true));
  }
  svg._geo = { x, pts, cross, L, R, W };

  renderHead(pts);
  renderMoves(moves);
}

function showTip(m, cx, cy, W) {
  tip.innerHTML = "";
  const th = document.createElement("div");
  th.className = "th";
  th.innerHTML = `<span></span><span data-dir="${dirOf(m.pct)}"></span>`;
  th.children[0].textContent = dayName.format(new Date(m.end * 1000));
  th.children[1].textContent = signed(m.pct);
  const p = document.createElement("p");
  p.textContent = m.text || stateLine(m);
  tip.append(th, p);
  const r = svg.getBoundingClientRect(), b = box.getBoundingClientRect();
  const scale = r.width / W;
  let left = r.left - b.left + cx * scale + 12;
  if (left + 250 > b.width) left -= 264;
  tip.style.left = `${Math.max(4, left)}px`;
  tip.style.top = `${r.top - b.top + cy * scale - 10}px`;
  tip.hidden = false;
}

function renderHead(pts) {
  $("[data-ch-sym]").textContent = view.symbol;
  $("[data-ch-label]").textContent = view.label;
  const last = pts[pts.length - 1], first = pts[0];
  const at = hover != null && pts[hover] ? pts[hover] : last;
  $("[data-ch-price]").textContent = fmt(at.c);
  const mv = $("[data-ch-move]");
  if (hover != null && pts[hover]) {
    mv.textContent = `${dayName.format(new Date(at.t * 1000)).toUpperCase()}`;
    mv.removeAttribute("data-dir");
  } else {
    const p = (last.c / first.c - 1) * 100;
    mv.textContent = `${signed(p)} ${range}`;
    mv.dataset.dir = dirOf(p);
  }
}

function renderMoves(moves) {
  const ul = $("[data-ch-moves]");
  $("[data-ch-count]").textContent = moves.length;
  $("[data-ch-legend]").hidden = !view.marked;
  ul.textContent = "";
  if (!view.marked) {
    ul.innerHTML = `<li class="ch-empty">Moves are read off the S&amp;P 500, so they're marked on the index cards and the VIX and not here.</li>`;
    return;
  }
  if (!moves.length) {
    ul.innerHTML = `<li class="ch-empty">Nothing big enough to mark in this range.</li>`;
    return;
  }
  for (const m of moves) {
    const li = document.createElement("li");
    li.dataset.id = m.id;
    if (sel === m.id) li.className = "on";
    const row = document.createElement("div");
    row.className = "row";
    const when = document.createElement("span");
    when.className = "when";
    when.textContent = dayName.format(new Date(m.end * 1000));
    const pct = document.createElement("span");
    pct.className = "pct";
    pct.dataset.dir = dirOf(m.pct);
    pct.textContent = signed(m.pct);
    row.append(when, pct);
    const kind = document.createElement("div");
    kind.className = "kind";
    kind.textContent = moveLabel(m);
    li.append(row, kind);
    if (m.text) {
      const p = document.createElement("p");
      p.textContent = m.text;
      li.append(p);
    }
    const st = stateLine(m);
    if (st) {
      const s = document.createElement("div");
      s.className = "state" + (m.state === "partial" ? " likely" : "");
      s.textContent = st;
      li.append(s);
    }
    if (m.links?.length) {
      const src = document.createElement("div");
      src.className = "src";
      for (const l of m.links) {
        const a = document.createElement("a");
        a.href = l.url;
        a.target = "_blank";
        a.rel = "noopener noreferrer";
        a.textContent = l.source + " ↗";
        a.title = l.title;
        src.append(a);
      }
      li.append(src);
    }
    li.addEventListener("click", (e) => {
      if (!e.target.closest("a")) select(sel === m.id ? null : m.id, false);
    });
    ul.append(li);
  }
}

function select(id, fromChart) {
  sel = id;
  render();
  if (fromChart && id) root.querySelector(`.ch-moves li[data-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: "nearest" });
}

function message(text) {
  const m = $(".ch-msg");
  m.textContent = text || "";
  m.hidden = !text;
}

async function load() {
  if (!key || loading) return;
  loading = true;
  const want = key;
  if (!view) message("Loading the chart…");
  try {
    const res = await fetch(`/api/chart/${encodeURIComponent(key)}`, { headers: { Accept: "application/json" } });
    const body = await res.json();
    if (want !== key) return;
    if (!res.ok) throw new Error(body.error || "The chart didn't load");
    view = body;
    view.points = view.points.map(([t, c]) => ({ t, c, day: nyDay.format(new Date(t * 1000)) }));
    fetchedAt = Date.now();
    if (!view.points.length) throw new Error("No closes yet");
    message("");
    render();
  } catch (err) {
    message(view ? "" : err.message || "The chart didn't load, try again in a minute.");
  } finally {
    loading = false;
  }
}

function open(k) {
  if (key !== k) {
    view = null;
    sel = null;
    hover = null;
    svg.textContent = "";
    $("[data-ch-moves]").textContent = "";
    $("[data-ch-label]").textContent = "";
    $("[data-ch-price]").textContent = "";
    $("[data-ch-move]").textContent = "";
  }
  key = k;
  lastFocus = document.activeElement;
  root.hidden = false;
  document.documentElement.classList.add("ch-locked");
  if (location.hash !== "#" + k) history.pushState(null, "", "#" + k);
  $(".ch-x").focus({ preventScroll: true });
  load();
}

function close() {
  if (root.hidden) return;
  root.hidden = true;
  tip.hidden = true;
  document.documentElement.classList.remove("ch-locked");
  if (location.hash) history.replaceState(null, "", location.pathname + location.search);
  lastFocus?.focus?.({ preventScroll: true });
}

function openable(node) {
  const card = node instanceof Element ? node.closest(".card[data-chart]") : null;
  return card ? card.dataset.key : null;
}

const hasCard = (k) => k && document.querySelector(`.card[data-chart][data-key="${CSS.escape(k)}"]`);

document.addEventListener("click", (e) => {
  const k = openable(e.target);
  if (k) open(k);
});
document.addEventListener("keydown", (e) => {
  if (!root.hidden && e.key === "Escape") {
    close();
    return;
  }
  if ((e.key === "Enter" || e.key === " ") && openable(e.target) && e.target.matches(".card")) {
    e.preventDefault();
    open(openable(e.target));
  }
});
root.addEventListener("click", (e) => {
  if (e.target === root || e.target.closest("[data-ch-close]")) close();
});
window.addEventListener("hashchange", () => {
  const k = location.hash.slice(1);
  if (hasCard(k)) open(k);
  else close();
});

root.querySelectorAll("[data-ch-range]").forEach((b) =>
  b.addEventListener("click", () => {
    range = b.dataset.chRange;
    root.querySelectorAll("[data-ch-range]").forEach((x) => x.setAttribute("aria-pressed", x === b));
    hover = null;
    render();
  }),
);

svg.addEventListener("pointermove", (e) => {
  const g = svg._geo;
  if (!view || !g) return;
  const r = svg.getBoundingClientRect();
  const px = ((e.clientX - r.left) / r.width) * g.W;
  const i = Math.round(((px - g.L) / (g.W - g.L - g.R)) * (g.pts.length - 1));
  hover = Math.max(0, Math.min(g.pts.length - 1, i));
  g.cross.setAttribute("x1", g.x(hover));
  g.cross.setAttribute("x2", g.x(hover));
  g.cross.setAttribute("visibility", "visible");
  renderHead(g.pts);
});
svg.addEventListener("pointerleave", (e) => {
  if (e.pointerType === "touch" || !svg._geo) return;
  hover = null;
  svg._geo.cross.setAttribute("visibility", "hidden");
  renderHead(svg._geo.pts);
});
new ResizeObserver(() => !root.hidden && render()).observe(box);

// live.js fires this on every market frame, which is the strip's own clock.
document.addEventListener("dash:market", () => {
  if (!root.hidden && Date.now() - fetchedAt >= REFRESH_MS) load();
});

const start = location.hash.slice(1);
if (hasCard(start)) open(start);
