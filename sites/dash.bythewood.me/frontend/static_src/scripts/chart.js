// The chart a market card opens into. 1D and 5D draw five minute closes from
// 4am to 8pm with each spike shaded where it happened, the longer ranges draw
// daily closes, and a big day on those opens into its own five minute day.

const NS = "http://www.w3.org/2000/svg";
const REFRESH_MS = 5 * 60 * 1000;
const RANGES = ["1D", "5D", "1M", "3M", "6M", "1Y"];
const DAYS = { "1M": 21, "3M": 63, "6M": 126, "1Y": 1e9 };
const REACH_DAYS = 59;

const nyDay = new Intl.DateTimeFormat("en-CA", { timeZone: "America/New_York", year: "numeric", month: "2-digit", day: "2-digit" });
const dayName = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", weekday: "short", month: "short", day: "numeric" });
const weekday = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", weekday: "short", day: "numeric" });
const monthName = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", month: "short" });
const clock = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", hour: "numeric", minute: "2-digit" });
const hourOf = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", hour: "numeric", hourCycle: "h23" });

// The daily view and each five minute view are kept apart, since switching
// between them shouldn't refetch either.
let views = {};
let key = null;
let range = "5D";
let day = null;
let sel = null;
let hover = null;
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
        ${RANGES.map((r) => `<button type="button" data-ch-range="${r}" aria-pressed="${r === range}">${r}</button>`).join("")}
      </div>
      <button class="ch-x" type="button" aria-label="Close" data-ch-close>&times;</button>
    </div>
  </header>
  <div class="ch-main">
    <div class="ch-chartbox">
      <div class="ch-legend" data-ch-legend><span data-ch-daylegend><i></i>BIG DAY, 1.5% OR MORE</span><span><i class="sp"></i>SPIKE, HALF A PERCENT INSIDE HALF AN HOUR</span><span class="ch-hint" data-ch-hint></span></div>
      <svg class="ch-chart" role="img" aria-label="Closes with market moves marked"></svg>
      <div class="ch-tip" hidden></div>
      <p class="ch-msg" hidden></p>
    </div>
    <aside class="ch-movebox">
      <header><span class="ch-lab">WHY IT MOVED</span><span class="ch-lab"><b data-ch-count>0</b> MOVES</span></header>
      <ul class="ch-moves" data-ch-moves></ul>
    </aside>
  </div>
  <p class="ch-foot">Moves are read off the S&amp;P 500 and explained from the news, the president's posts and the White House, then a web search when those don't say. A line only names what its sources do, and a move the news can't explain says so. The index cards draw their futures on 1D and 5D, since the cash index stops at the bell. None of this is advice.</p>
</section>`;
document.body.append(root);

const $ = (s) => root.querySelector(s);
const svg = $(".ch-chart");
const box = $(".ch-chartbox");
const tip = $(".ch-tip");

const intraday = () => day !== null || range === "1D" || range === "5D";
const viewKey = () => (day ? `day:${day}` : intraday() ? "5d" : "daily");
const current = () => views[viewKey()];
const decimals = () => current()?.decimals ?? 2;
const fmt = (x) => x.toLocaleString("en-US", { minimumFractionDigits: decimals(), maximumFractionDigits: decimals() });
const signed = (p) => (p >= 0 ? "+" : "−") + Math.abs(p).toFixed(2) + "%";
const dirOf = (p) => (p >= 0 ? "up" : "down");
const ageDays = (d) => (Date.now() - new Date(d + "T12:00:00Z").getTime()) / 86400000;
const reachable = (d) => ageDays(d) <= REACH_DAYS;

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
  const v = current();
  let pts = v.points;
  if (!intraday()) pts = pts.slice(-DAYS[range]);
  else if (!day && range === "1D") {
    const last = pts[pts.length - 1].day;
    pts = pts.filter((p) => p.day === last);
  }
  const days = new Set(pts.map((p) => p.day));
  const t0 = pts[0].t, t1 = pts[pts.length - 1].t;
  const moves = v.moves.filter((m) => (m.kind === "spike" && intraday() ? m.end >= t0 - 300 && m.start <= t1 + 300 : days.has(m.day)));
  return { v, pts, moves };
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

// nearest is the index of the bar closest to t, for placing a move on the line.
function nearest(pts, t) {
  let best = 0;
  for (let i = 0; i < pts.length; i++) if (Math.abs(pts[i].t - t) < Math.abs(pts[best].t - t)) best = i;
  return best;
}

function render() {
  const v = current();
  if (!v || !v.points.length) return;
  hover = null;
  tip.hidden = true;
  const { pts, moves } = shown();
  const W = Math.max(320, box.clientWidth - 22);
  const H = Math.round(Math.min(440, Math.max(260, W * 0.5)));
  const L = 6, R = 62, T = 14, B = 24;
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("height", H);
  svg.textContent = "";

  const lo = Math.min(...pts.map((p) => p.c)), hi = Math.max(...pts.map((p) => p.c));
  const pad = (hi - lo) * 0.08 || hi * 0.002;
  const y0 = lo - pad, y1 = hi + pad;
  const x = (i) => L + (i / Math.max(1, pts.length - 1)) * (W - L - R);
  const y = (val) => T + (1 - (val - y0) / (y1 - y0)) * (H - T - B);

  const step = niceStep(y1 - y0, 5);
  for (let val = Math.ceil(y0 / step) * step; val <= y1; val += step) {
    el("line", { class: "grid", x1: L, x2: W - R, y1: y(val), y2: y(val) }, svg);
    el("text", { class: "tick", x: W - R + 6, y: y(val) + 3.5 }, svg).textContent = fmt(val).replace(/\.\d+$/, "");
  }

  // Spikes are bands across the minutes they happened, drawn under the line.
  const marks = [];
  for (const m of moves) {
    if (m.kind === "spike" && intraday()) {
      const a = nearest(pts, m.start), b = nearest(pts, m.end);
      const band = el("rect", { class: `band ${m.pct >= 0 ? "up" : "dn"}${sel === m.id ? " on" : ""}`, x: x(a), y: T, width: Math.max(3, x(b) - x(a)), height: H - T - B }, svg);
      band.addEventListener("click", () => select(m.id, true));
      marks.push({ m, i: b, cy: y(pts[b].c) + (m.pct >= 0 ? -12 : 12) });
    } else if (m.kind === "spike") {
      const i = pts.findIndex((p) => p.day === m.day);
      if (i >= 0) marks.push({ m, i, cy: y(pts[i].c) + (m.pct >= 0 ? -12 : 12) });
    } else {
      let i = pts.findIndex((p) => p.day === m.day);
      if (intraday()) i = nearest(pts, m.end);
      if (i >= 0) marks.push({ m, i, cy: y(pts[i].c) });
    }
  }

  if (intraday()) {
    // Sunday evening's futures are a sliver beside Monday, so a label too close
    // to the last one is skipped.
    let last = "", lastX = -99;
    pts.forEach((p, i) => {
      if (p.day !== last) {
        if (last) el("line", { class: "daysep", x1: x(i), x2: x(i), y1: T, y2: H - B }, svg);
        if (!(range === "1D" || day) && x(i) - lastX > 48) {
          el("text", { class: "tick", x: x(i) + 4, y: H - 6 }, svg).textContent = weekday.format(new Date(p.t * 1000)).toUpperCase();
          lastX = x(i);
        }
        last = p.day;
      }
    });
    if (range === "1D" || day) {
      let lastHour = -1;
      pts.forEach((p, i) => {
        const h = +hourOf.format(new Date(p.t * 1000));
        if (h !== lastHour && h % 2 === 0 && i > 0) el("text", { class: "tick", x: x(i), y: H - 6, "text-anchor": "middle" }, svg).textContent = clock.format(new Date(p.t * 1000)).replace(":00", "");
        lastHour = h;
      });
    }
  } else {
    let lastMonth = "";
    pts.forEach((p, i) => {
      const m = monthName.format(new Date(p.t * 1000));
      if (m !== lastMonth) {
        if (lastMonth || DAYS[range] <= 21) el("text", { class: "tick", x: x(i), y: H - 6, "text-anchor": "middle" }, svg).textContent = DAYS[range] <= 21 ? dayName.format(new Date(p.t * 1000)).toUpperCase() : m.toUpperCase();
        lastMonth = m;
      }
    });
  }

  const line = pts.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(p.c).toFixed(1)}`).join("");
  el("path", { class: "area", d: `${line}L${x(pts.length - 1)},${H - B}L${x(0)},${H - B}Z` }, svg);
  el("path", { class: "line", d: line }, svg);
  const cross = el("line", { class: "cross", x1: 0, x2: 0, y1: T, y2: H - B, visibility: "hidden" }, svg);

  for (const { m, i, cy } of marks) {
    const cls = `mk ${m.pct >= 0 ? "up" : "dn"}${m.state === "pending" ? " wait" : ""}${sel === m.id ? " on" : ""}`;
    const g = el("g", { class: cls, tabindex: 0, role: "button", "aria-label": `${dayName.format(new Date(m.end * 1000))} ${signed(m.pct)}` }, svg);
    const cx = x(i);
    if (m.kind === "day") el("circle", { cx, cy, r: 4.5 }, g);
    else el("rect", { x: cx - 3.5, y: cy - 3.5, width: 7, height: 7, transform: `rotate(45 ${cx} ${cy})` }, g);
    const act = () => (!intraday() && reachable(m.day) ? drill(m.day, m.id) : select(m.id, true));
    g.addEventListener("click", act);
    g.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        act();
      }
    });
    g.addEventListener("pointerenter", () => showTip(m, cx, cy, W));
    g.addEventListener("pointerleave", () => (tip.hidden = true));
  }
  svg._geo = { x, pts, cross, L, R, W };

  $("[data-ch-daylegend]").hidden = intraday();
  $("[data-ch-hint]").textContent = !intraday() ? "CLICK A MARK TO SEE THAT DAY IN FIVE MINUTE BARS" : day ? dayName.format(new Date(pts[0].t * 1000)).toUpperCase() + ", 4AM TO 8PM ET" : "";
  renderHead(pts);
  renderMoves(moves);
}

function showTip(m, cx, cy, W) {
  tip.innerHTML = "";
  const th = document.createElement("div");
  th.className = "th";
  th.innerHTML = `<span></span><span data-dir="${dirOf(m.pct)}"></span>`;
  th.children[0].textContent = m.kind === "spike" ? `${dayName.format(new Date(m.end * 1000))}, ${clock.format(new Date(m.start * 1000))}` : dayName.format(new Date(m.end * 1000));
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
  const v = current();
  $("[data-ch-sym]").textContent = v.symbol;
  $("[data-ch-label]").textContent = v.label;
  const last = pts[pts.length - 1], first = pts[0];
  const at = hover != null && pts[hover] ? pts[hover] : last;
  $("[data-ch-price]").textContent = fmt(at.c);
  const mv = $("[data-ch-move]");
  if (hover != null && pts[hover]) {
    const d = new Date(at.t * 1000);
    mv.textContent = (intraday() ? `${weekday.format(d)} ${clock.format(d)}` : dayName.format(d)).toUpperCase();
    mv.removeAttribute("data-dir");
  } else {
    const p = (last.c / first.c - 1) * 100;
    mv.textContent = `${signed(p)} ${day ? "ON THE DAY" : range}`;
    mv.dataset.dir = dirOf(p);
  }
}

function renderMoves(moves) {
  const v = current();
  const ul = $("[data-ch-moves]");
  $("[data-ch-count]").textContent = moves.length;
  $("[data-ch-legend]").hidden = !v.marked;
  ul.textContent = "";
  if (!v.marked) {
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
    const src = document.createElement("div");
    src.className = "src";
    for (const l of m.links || []) {
      const a = document.createElement("a");
      a.href = l.url;
      a.target = "_blank";
      a.rel = "noopener noreferrer";
      a.textContent = l.source + " ↗";
      a.title = l.title;
      src.append(a);
    }
    if (!intraday() && reachable(m.day)) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "drill";
      b.textContent = "SEE THE DAY";
      b.addEventListener("click", (e) => {
        e.stopPropagation();
        drill(m.day, m.id);
      });
      src.append(b);
    }
    if (src.children.length) li.append(src);
    li.addEventListener("click", (e) => {
      if (!e.target.closest("a, button")) select(sel === m.id ? null : m.id, false);
    });
    ul.append(li);
  }
}

function select(id, fromChart) {
  sel = id;
  render();
  if (fromChart && id) root.querySelector(`.ch-moves li[data-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: "nearest" });
}

function pressRange() {
  root.querySelectorAll("[data-ch-range]").forEach((x) => x.setAttribute("aria-pressed", !day && x.dataset.chRange === range));
}

function drill(d, id) {
  day = d;
  sel = id || null;
  pressRange();
  show();
}

function message(text) {
  const m = $(".ch-msg");
  m.textContent = text || "";
  m.hidden = !text;
}

function url() {
  const base = `/api/chart/${encodeURIComponent(key)}`;
  if (day) return `${base}?day=${day}`;
  return intraday() ? `${base}?range=5d` : base;
}

async function load(want) {
  if (!key || loading) return;
  loading = true;
  const forKey = key;
  if (!views[want]) {
    svg.textContent = "";
    message("Loading the chart…");
  }
  try {
    const res = await fetch(url(), { headers: { Accept: "application/json" } });
    const body = await res.json();
    if (forKey !== key) return;
    if (!res.ok) throw new Error(body.error || "The chart didn't load");
    body.points = body.points.map(([t, c]) => ({ t, c, day: nyDay.format(new Date(t * 1000)) }));
    if (!body.points.length) throw new Error("No closes yet");
    body.fetchedAt = Date.now();
    views[want] = body;
    if (want === viewKey()) {
      message("");
      render();
    }
  } catch (err) {
    if (want === viewKey()) message(views[want] ? "" : err.message || "The chart didn't load, try again in a minute.");
  } finally {
    loading = false;
  }
}

// show draws what's cached and fetches when there's nothing or it's stale.
function show() {
  const want = viewKey();
  const v = views[want];
  if (v) {
    message("");
    render();
  }
  if (!v || Date.now() - v.fetchedAt >= REFRESH_MS) load(want);
}

function open(k) {
  if (key !== k) {
    views = {};
    sel = null;
    day = null;
    svg.textContent = "";
    $("[data-ch-moves]").textContent = "";
    $("[data-ch-label]").textContent = "";
    $("[data-ch-price]").textContent = "";
    $("[data-ch-move]").textContent = "";
    pressRange();
  }
  key = k;
  lastFocus = document.activeElement;
  root.hidden = false;
  document.documentElement.classList.add("ch-locked");
  if (location.hash !== "#" + k) history.pushState(null, "", "#" + k);
  $(".ch-x").focus({ preventScroll: true });
  show();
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
    day = null;
    pressRange();
    show();
  }),
);

svg.addEventListener("pointermove", (e) => {
  const g = svg._geo;
  if (!current() || !g) return;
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
new ResizeObserver(() => !root.hidden && current() && render()).observe(box);

// live.js fires this on every market frame, which is the strip's own clock.
document.addEventListener("dash:market", () => {
  const v = current();
  if (!root.hidden && v && Date.now() - v.fetchedAt >= REFRESH_MS) load(viewKey());
});

const start = location.hash.slice(1);
if (hasCard(start)) open(start);
