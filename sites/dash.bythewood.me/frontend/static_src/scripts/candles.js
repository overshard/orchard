// The candle sheet a market card opens into. It reads /api/candles, draws the
// session, and refetches each time a market frame lands while it's open, so it
// moves with the strip without a poll of its own.

const NS = "http://www.w3.org/2000/svg";
const SIDE = { bull: "BULLISH LEAN", bear: "BEARISH LEAN", warn: "CAUTION", info: "CONTEXT" };
const REFRESH_MS = 25000;

const GLOSS = [
  ["Candle", "One box of time. The fat part is the body, from where it opened to where it closed. The thin lines are wicks, the highest and lowest it traded.", [[3, 8, 1.5, 9], [8, 3.5, 2, 9.5]]],
  ["Wicks", "Where price went and got pushed back. A long wick on top means it went up and was sold back down, a long one underneath means the reverse.", [[4, 5, 3.5, 9.5], [6, 5, 0.5, 6.5]]],
  ["Doji", "Open and close at nearly the same price. Indecision, matters at the end of a move and means little in chop.", [[5, 5.1, 1.5, 8.5]]],
  ["Hammer", "Long lower wick and a small body on top, at a low. Sellers pushed and lost. The bullish one.", [[8, 6.5, 6, 8.5], [6.5, 5, 4.5, 7], [4.6, 5.4, 1, 5.6]]],
  ["Shooting star", "Long upper wick and a small body on the bottom, at a high. Buyers pushed and lost.", [[2, 4, 1.6, 4.3], [4, 6, 3.8, 6.3], [5.8, 6.3, 5.5, 9.6]]],
  ["Engulfing", "A body that covers the whole body before it, in the other color. One side wiped out the other in a single candle.", [[4, 6, 3.6, 6.4], [6.6, 3, 2.6, 7]]],
  ["VWAP", "Volume weighted average price, roughly what the average buyer paid in the session. Above it the day leans up, below it down.", "vwap"],
  ["Whipsaw", "A break of a level that reverses right away and traps whoever acted on it. A sign the market is undecided there.", [[6, 6.4, 5.6, 6.8], [6.4, 3.6, 3.2, 6.6], [3.6, 7, 3.4, 7.4]]],
  ["Opening range", "The high and low of the first 30 minutes. A close outside it on heavy volume is a breakout.", "range"],
];

const et = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", hour: "numeric", minute: "2-digit" });
const clockAt = (unix) => et.format(new Date(unix * 1000)).replace(/\s?[AP]M$/, "");
const minuteOf = (unix) => {
  const p = et.formatToParts(new Date(unix * 1000));
  return +p.find((x) => x.type === "minute").value;
};

let view = null;
let key = null;
let step = 5;
let cur = 0;
let sel = null;
let hover = null;
let filter = "all";
let playing = 0;
let speed = 1;
let fetchedAt = 0;
let loading = false;
let lastFocus = null;

const root = document.createElement("div");
root.className = "cs-overlay";
root.hidden = true;
root.innerHTML = `
<section class="cs-sheet" role="dialog" aria-modal="true" aria-labelledby="cs-title">
  <div class="bracket tl"></div><div class="bracket tr"></div><div class="bracket bl"></div><div class="bracket br"></div>
  <header class="cs-head">
    <div class="cs-who"><span class="cs-lab" data-cs-sym></span><h2 id="cs-title" data-cs-label></h2></div>
    <div class="cs-px"><span class="cs-big" data-cs-price></span><span class="cs-mv" data-cs-move></span></div>
    <div class="cs-head-r">
      <span class="cs-state" data-cs-state></span>
      <div class="cs-seg" role="group" aria-label="Candle size">
        <button type="button" data-cs-step="5" aria-pressed="true">5M</button>
        <button type="button" data-cs-step="15" aria-pressed="false">15M</button>
      </div>
      <button class="cs-x" type="button" aria-label="Close" data-cs-close>&times;</button>
    </div>
  </header>
  <div class="cs-read"><span class="cs-lab">LATEST</span><span data-cs-read></span></div>
  <div class="cs-main">
    <div class="cs-left">
      <div class="cs-chartbox" tabindex="0" aria-label="Chart, the arrow keys step through the candles">
        <div class="cs-legend"><span><i class="vw"></i>VWAP</span><span data-cs-or-legend><i class="or"></i>OPENING RANGE</span><span><i class="pc"></i>LAST CLOSE</span><span class="cs-hint">HOVER A CANDLE TO READ IT</span></div>
        <svg class="cs-chart" role="img" aria-label="Candles with signal markers"></svg>
        <div class="cs-tip" hidden></div>
        <p class="cs-msg" hidden></p>
      </div>
      <div class="cs-readout" hidden></div>
      <div class="cs-controls">
        <button class="cs-play" type="button" data-cs-play>REPLAY SESSION</button>
        <div class="cs-seg" role="group" aria-label="Replay speed">
          <button type="button" data-cs-speed="1" aria-pressed="true">1×</button>
          <button type="button" data-cs-speed="3" aria-pressed="false">3×</button>
        </div>
        <input class="cs-scrub" type="range" min="0" max="0" value="0" aria-label="Scrub through the session" data-cs-scrub>
        <span class="cs-now" data-cs-now></span>
      </div>
    </div>
    <aside class="cs-feedbox">
      <header>
        <div class="cs-seg" role="group" aria-label="Show signals">
          <button type="button" data-cs-filter="all" aria-pressed="true">ALL</button>
          <button type="button" data-cs-filter="levels" aria-pressed="false">LEVELS</button>
          <button type="button" data-cs-filter="candles" aria-pressed="false">CANDLES</button>
        </div>
        <span class="cs-lab"><b data-cs-count>0</b> SHOWN</span>
      </header>
      <ul class="cs-feed" data-cs-feed></ul>
    </aside>
  </div>
  <div class="cs-learn">
    <span class="cs-lab">HOW TO READ THIS</span>
    <div class="cs-gloss" data-cs-gloss></div>
    <p class="cs-foot">Signals only read candles that have closed, so a replay shows each one at the moment it could be known. Candle patterns on short timeframes are weak on their own, which is why each one carries how it has done here over the last sixty days. None of this is advice.</p>
  </div>
</section>`;
document.body.append(root);

const $ = (sel) => root.querySelector(sel);
const svg = $(".cs-chart");
const box = $(".cs-chartbox");

function fmt(x) {
  const d = view ? view.decimals : 2;
  return x.toLocaleString("en-US", { minimumFractionDigits: d, maximumFractionDigits: d });
}
const pts = (x) => (x >= 0 ? "+" : "−") + fmt(Math.abs(x));
const pct = (x) => (x >= 0 ? "+" : "−") + Math.abs(x * 100).toFixed(2) + "%";
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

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

function barClock(i) {
  return clockAt(view.bars[i].t);
}

function render() {
  if (!view || !view.bars.length) return;
  const bars = view.bars;
  const W = Math.max(280, box.clientWidth - 2);
  const phone = W < 560;
  const R = phone ? 54 : 66;
  const L = 6;
  const T = 12;
  const PH = phone ? 230 : 330;
  const VG = 10;
  const VH = phone ? 48 : 64;
  const H = T + PH + VG + VH + 22;
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("height", H);
  svg.textContent = "";

  const vis = bars.slice(0, cur + 1);
  const cw = (W - L - R) / view.slots;
  const x = (slot) => L + cw * (slot + 0.5);
  let lo = Math.min(...vis.map((b) => b.l));
  let hi = Math.max(...vis.map((b) => b.h));
  // The last close only joins the scale when it wouldn't squash the session
  // into a corner, which a big gap would.
  if (view.previous > 0) {
    const nlo = Math.min(lo, view.previous);
    const nhi = Math.max(hi, view.previous);
    if (nhi - nlo <= (hi - lo) * 1.6) [lo, hi] = [nlo, nhi];
  }
  const pad = (hi - lo) * 0.14 || 1;
  lo -= pad;
  hi += pad;
  const y = (p) => T + ((hi - p) / (hi - lo)) * PH;
  const vmax = Math.max(1, ...vis.map((b) => b.v));
  const base = T + PH + VG + VH;
  const vy = (v) => base - (v / vmax) * VH;
  const last = vis[vis.length - 1];

  if (view.lunch && last.slot >= view.lunch[0]) {
    const a = view.lunch[0];
    const b = Math.min(last.slot + 1, view.lunch[1]);
    el("rect", { x: L + cw * a, y: T, width: cw * (b - a), height: PH + VG + VH, class: "lunch" }, svg);
    el("text", { x: L + cw * a + 6, y: T + PH - 8, class: "zone" }, svg).textContent = "LUNCH LULL";
  }

  const st = niceStep(hi - lo, phone ? 4 : 6);
  for (let p = Math.ceil(lo / st) * st; p <= hi; p += st) {
    el("line", { x1: L, x2: W - R, y1: y(p), y2: y(p), class: "grid" }, svg);
    el("text", { x: W - R + 6, y: y(p) + 3.5, class: "tick" }, svg).textContent = fmt(p).replace(/\.\d+$/, "");
  }
  // An hour line on the hour, every second or fourth hour when the session is
  // long or the screen is narrow.
  const every = (view.slots * view.step > 600 ? 4 : 1) * (phone ? 2 : 1);
  let lastLabel = -Infinity;
  for (let s = 0; s <= view.slots; s++) {
    const t = view.start + s * view.step * 60;
    const hour = new Date(t * 1000).toLocaleString("en-US", { timeZone: "America/New_York", hour: "numeric", hour12: false });
    if (s !== 0 && (minuteOf(t) !== 0 || +hour % every !== 0)) continue;
    const xx = L + cw * s;
    el("line", { x1: xx, x2: xx, y1: T, y2: base, class: "grid" }, svg);
    if ((s < view.slots - 2 || s === view.slots) && xx - lastLabel > 44) {
      lastLabel = xx;
      el("text", { x: xx, y: H - 6, class: "tick", "text-anchor": s === 0 ? "start" : s === view.slots ? "end" : "middle" }, svg).textContent = clockAt(t);
    }
  }

  if (view.previous > 0 && view.previous > lo && view.previous < hi) {
    el("line", { x1: L, x2: W - R, y1: y(view.previous), y2: y(view.previous), class: "prev" }, svg);
    el("text", { x: L + 4, y: y(view.previous) - 5, class: "lbl" }, svg).textContent = "LAST CLOSE " + fmt(view.previous);
  }
  if (view.or_bars > 0 && cur >= view.or_bars - 1) {
    el("rect", { x: L, y: y(view.or_high), width: cw * (last.slot + 1), height: y(view.or_low) - y(view.or_high), class: "orng" }, svg);
    el("text", { x: L + 4, y: y(view.or_low) + 12, class: "lbl or" }, svg).textContent = "OPENING RANGE";
  }
  if (sel && sel.at <= cur) {
    const a = bars[Math.min(sel.bar, sel.at)].slot;
    const b = bars[sel.type === "whipsaw" ? sel.at : sel.bar].slot;
    el("rect", { x: L + cw * a, y: T, width: cw * (b - a + 1), height: PH + VG + VH, class: "selband" }, svg);
  }

  const vp = vis.map((b, i) => `${i ? "L" : "M"}${x(b.slot).toFixed(1)},${y(view.vwap[i]).toFixed(1)}`).join("");
  el("path", { d: vp, class: "vwap" }, svg);
  const vwNow = view.vwap[cur];
  el("text", { x: Math.min(x(last.slot) + 4, W - R - 30), y: y(vwNow) + (vwNow > last.c ? -5 : 12), class: "lbl vw" }, svg).textContent = "VWAP";

  const bw = Math.max(1.5, cw * 0.64);
  vis.forEach((b, i) => {
    const k = b.c >= b.o ? "up" : "dn";
    el("line", { x1: x(b.slot), x2: x(b.slot), y1: y(b.h), y2: y(b.l), class: "wick " + k }, svg);
    const top = y(Math.max(b.o, b.c));
    const forming = view.forming && i === bars.length - 1 ? " forming" : "";
    el("rect", { x: x(b.slot) - bw / 2, y: top, width: bw, height: Math.max(1, Math.abs(y(b.o) - y(b.c))), class: "body " + k + forming }, svg);
    el("rect", { x: x(b.slot) - bw / 2, y: vy(b.v), width: bw, height: base - vy(b.v), class: "vol " + k + (hover === i ? " hot" : "") }, svg);
  });
  el("line", { x1: L, x2: W - R, y1: base, y2: base, class: "base" }, svg);
  el("text", { x: L + 4, y: T + PH + VG + 10, class: "lbl" }, svg).textContent = "VOLUME";

  const dir = view.previous && last.c < view.previous ? "dn" : "up";
  const ly = y(last.c);
  el("line", { x1: x(last.slot), x2: W - R, y1: ly, y2: ly, class: "last " + dir }, svg);
  el("rect", { x: W - R + 1, y: ly - 8, width: R - 2, height: 16, class: "tag " + dir }, svg);
  el("text", { x: W - R + 5, y: ly + 4, class: "tagt" }, svg).textContent = fmt(last.c).replace(/,/g, "");

  if (hover != null && hover <= cur) el("line", { x1: x(bars[hover].slot), x2: x(bars[hover].slot), y1: T, y2: base, class: "cross" }, svg);

  const stack = {};
  shown().forEach((s) => {
    const b = bars[s.bar];
    const below = s.side === "bull";
    const k = s.bar + (below ? "b" : "a");
    const n = (stack[k] = (stack[k] || 0) + 1);
    const off = 14 + (n - 1) * 20;
    const py = below ? y(b.l) + off : y(b.h) - off;
    const g = el("g", { class: "pin " + s.side + (sel === s ? " on" : ""), tabindex: 0, role: "button", "aria-label": `${s.title} at ${barClock(s.bar)}` }, svg);
    el("line", { x1: x(b.slot), x2: x(b.slot), y1: below ? y(b.l) + 2 : y(b.h) - 2, y2: below ? py - 8 : py + 8, class: "stem" }, g);
    el("circle", { cx: x(b.slot), cy: py, r: 8 }, g);
    el("text", { x: x(b.slot), y: py + 3.5, "text-anchor": "middle" }, g).textContent = s.n;
    const pick = (e) => {
      e.stopPropagation();
      select(s, true);
    };
    g.addEventListener("click", pick);
    g.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") pick(e);
    });
  });

  svg._geo = { L, cw, y, x };
  renderHead();
  renderFeed();
  renderTip();
  const scrub = $("[data-cs-scrub]");
  scrub.max = bars.length - 1;
  scrub.value = cur;
  const end = cur === bars.length - 1 ? (view.forming ? " · FORMING" : view.live ? " · LIVE" : " · LAST") : "";
  $("[data-cs-now]").textContent = barClock(cur) + end;
}

function shown() {
  return view.marks.filter((s) => s.at <= cur && (filter === "all" || s.group === filter));
}

function renderHead() {
  const c = view.bars[cur].c;
  $("[data-cs-label]").textContent = view.label;
  $("[data-cs-sym]").textContent = `${view.symbol} · ${view.session} · ${view.day.toUpperCase()}`;
  $("[data-cs-price]").textContent = fmt(c);
  const mv = $("[data-cs-move]");
  if (view.previous > 0) {
    mv.textContent = `${pts(c - view.previous)}  ${pct((c - view.previous) / view.previous)}`;
    mv.dataset.dir = c >= view.previous ? "up" : "down";
  } else {
    mv.textContent = "";
  }
  const state = $("[data-cs-state]");
  state.textContent = view.live ? "LIVE" : "CLOSED";
  state.dataset.live = view.live ? "1" : "";
  $("[data-cs-or-legend]").hidden = !view.or_bars;
  const latest = view.marks.filter((s) => s.at <= cur).pop();
  $("[data-cs-read]").innerHTML = latest ? `<b>${barClock(latest.at)}</b> ${esc(latest.title)}. ${esc(latest.short)}` : "Nothing has fired yet this session.";
}

// What price did over the half hour after a signal could be known, so a reader
// learns which ones tend to play out instead of taking the label's word.
function outcome(s) {
  if (s.side !== "bull" && s.side !== "bear") return "";
  const end = s.at + 30 / view.step;
  if (end > cur) return '<span class="oc wait">30 MIN LATER · WATCHING</span>';
  const mv = view.bars[end].c - view.bars[s.at].c;
  const ok = s.side === "bull" ? mv > 0 : mv < 0;
  return `<span class="oc ${ok ? "yes" : "no"}">30 MIN LATER · ${pts(mv)} · ${ok ? "PLAYED OUT" : "DIDN'T"}</span>`;
}

function record(s) {
  const r = (view.records || {})[s.type];
  const name = view.label;
  if (!r || r[1] === 0) return `<h4>Last 60 days on the ${esc(name)}</h4><p>Not seen yet in the history, or the history hasn't loaded.</p>`;
  if (s.side !== "bull" && s.side !== "bear") return `<h4>Last 60 days on the ${esc(name)}</h4><p>Seen ${r[1]} times. It doesn't point a direction, so there's no hit rate.</p>`;
  if (r[1] < 8) return `<h4>Last 60 days on the ${esc(name)}</h4><p>Went the way it leans ${r[0]} of ${r[1]} times, too few to say much.</p>`;
  return `<h4>Last 60 days on the ${esc(name)}</h4><p>Went the way it leans 30 minutes later ${Math.round((r[0] / r[1]) * 100)}% of ${r[1]} times. A coin flip is 50%.</p>`;
}

function renderFeed() {
  const list = $("[data-cs-feed]");
  const sigs = shown();
  $("[data-cs-count]").textContent = sigs.length;
  list.textContent = "";
  if (!sigs.length) {
    const li = document.createElement("li");
    li.className = "cs-empty";
    li.textContent = filter === "all" ? "Nothing has fired yet this session." : "None of these yet this session.";
    list.append(li);
    return;
  }
  [...sigs].reverse().forEach((s) => {
    const li = document.createElement("li");
    li.className = "sig " + s.side + (sel === s ? " on" : "") + (playing && s.at === cur ? " new" : "");
    li.innerHTML =
      `<button type="button" aria-expanded="${sel === s}"><span class="n">${s.n}</span><span class="tt"><span class="row"><span class="nm">${esc(s.title)}</span><span class="tm">${barClock(s.bar)}</span></span><span class="sh">${esc(s.short)}</span>${outcome(s)}</span></button>` +
      (sel === s
        ? `<div class="more"><span class="chip">${SIDE[s.side]}</span><h4>What happened</h4><p>${esc(s.what)}</p><h4>What it tends to say</h4><p>${esc(s.means)}</p><h4>How much to trust it</h4><p>${esc(s.trust)}</p>${record(s)}</div>`
        : "");
    li.querySelector("button").addEventListener("click", () => select(sel === s ? null : s, false));
    list.append(li);
  });
}

function select(s, fromChart) {
  sel = s;
  render();
  if (fromChart && s) root.querySelector(".cs-feed .on")?.scrollIntoView({ block: "nearest", behavior: "smooth" });
}

function readCandle(b, i) {
  const body = Math.abs(b.c - b.o);
  const range = b.h - b.l || 1e-9;
  const up = b.c >= b.o;
  const upper = b.h - Math.max(b.o, b.c);
  const lower = Math.min(b.o, b.c) - b.l;
  let s;
  if (body <= 0.1 * range) s = "Almost no body, it ended where it started. Nobody won this one.";
  else if (upper >= 2 * body && upper > lower) s = `Long upper wick, it got up to ${fmt(b.h)} and was pushed back down.`;
  else if (lower >= 2 * body) s = `Long lower wick, it dropped to ${fmt(b.l)} and was bought back up.`;
  else if (body >= 0.7 * range) s = up ? "Mostly body, buyers were in charge the whole candle." : "Mostly body, sellers were in charge the whole candle.";
  else s = up ? "Closed higher than it opened, with some back and forth." : "Closed lower than it opened, with some back and forth.";
  const normal = view.normal && view.normal[i];
  let v = "";
  if (!b.v) v = "No volume on this one.";
  else if (normal) {
    const vm = b.v / normal;
    v = vm > 1.6 ? `Volume ${vm.toFixed(1)}× normal for ${barClock(i)}.` : vm < 0.75 ? `Light volume for ${barClock(i)}.` : `Normal volume for ${barClock(i)}.`;
  }
  return { s, v };
}

function renderTip() {
  const tip = $(".cs-tip");
  const ro = $(".cs-readout");
  const phone = box.clientWidth < 560;
  if (hover == null || hover > cur) {
    tip.hidden = true;
    ro.hidden = !phone;
    ro.innerHTML = phone ? '<p class="dim">Tap a candle to read it.</p>' : "";
    return;
  }
  const b = view.bars[hover];
  const { s, v } = readCandle(b, hover);
  const html =
    `<div class="th"><span>${barClock(hover)}${view.step === 5 ? "" : " · 15M"}</span><span data-dir="${b.c >= b.o ? "up" : "down"}">${pts(b.c - b.o)}</span></div>` +
    `<dl><dt>O</dt><dd>${fmt(b.o)}</dd><dt>H</dt><dd>${fmt(b.h)}</dd><dt>L</dt><dd>${fmt(b.l)}</dd><dt>C</dt><dd>${fmt(b.c)}</dd></dl>` +
    `<p>${s}</p>${v ? `<p class="dim">${v}</p>` : ""}`;
  if (phone) {
    ro.innerHTML = html;
    ro.hidden = false;
    tip.hidden = true;
    return;
  }
  ro.hidden = true;
  tip.innerHTML = html;
  tip.hidden = false;
  const g = svg._geo;
  const xx = g.x(b.slot);
  const left = xx + 14 + 216 > box.clientWidth ? xx - 14 - 216 : xx + 14;
  tip.style.left = Math.max(0, left) + "px";
  tip.style.top = Math.max(26, g.y(b.h) + 6) + "px";
}

function message(text) {
  const m = $(".cs-msg");
  m.textContent = text || "";
  m.hidden = !text;
  svg.style.visibility = text && !view ? "hidden" : "";
}

async function load(keepPlace) {
  if (!key || loading) return;
  loading = true;
  const want = `${key}:${step}`;
  if (!view) message("Loading candles…");
  try {
    const res = await fetch(`/api/candles/${encodeURIComponent(key)}?step=${step}`, { headers: { Accept: "application/json" } });
    const body = await res.json();
    if (want !== `${key}:${step}`) return;
    if (!res.ok) throw new Error(body.error || "Candles didn't load");
    const atEnd = !view || cur >= view.bars.length - 1;
    const selType = sel && [sel.type, sel.bar];
    view = body;
    view.bars = view.bars.map(([t, slot, o, h, l, c, v]) => ({ t, slot, o, h, l, c, v }));
    view.marks = (view.marks || []).map((m, i) => ({ ...m, n: i + 1 }));
    fetchedAt = Date.now();
    if (!view.bars.length) throw new Error("No candles for this session yet");
    if (!keepPlace || atEnd || cur >= view.bars.length) cur = view.bars.length - 1;
    sel = selType ? view.marks.find((m) => m.type === selType[0] && m.bar === selType[1]) || null : null;
    message("");
    render();
  } catch (err) {
    message(view ? "" : err.message || "Candles didn't load, try again in a minute.");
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
    $("[data-cs-feed]").textContent = "";
    $("[data-cs-read]").textContent = "";
    $("[data-cs-label]").textContent = "";
    $("[data-cs-price]").textContent = "";
    $("[data-cs-move]").textContent = "";
  }
  key = k;
  lastFocus = document.activeElement;
  root.hidden = false;
  document.documentElement.classList.add("cs-locked");
  if (location.hash !== "#" + k) history.pushState(null, "", "#" + k);
  root.querySelector(".cs-x").focus({ preventScroll: true });
  load(false);
}

function close() {
  if (root.hidden) return;
  stop();
  root.hidden = true;
  document.documentElement.classList.remove("cs-locked");
  if (location.hash) history.replaceState(null, "", location.pathname + location.search);
  lastFocus?.focus?.({ preventScroll: true });
}

function stop() {
  clearInterval(playing);
  playing = 0;
  $("[data-cs-play]").textContent = view && cur < view.bars.length - 1 ? "RESUME" : "REPLAY SESSION";
}

function tick() {
  if (!view || cur >= view.bars.length - 1) {
    stop();
    render();
    return;
  }
  cur++;
  render();
}

function play() {
  if (!view) return;
  if (playing) {
    stop();
    render();
    return;
  }
  if (cur >= view.bars.length - 1) {
    cur = Math.max(0, (view.or_bars || 2) - 1);
    sel = null;
  }
  $("[data-cs-play]").textContent = "PAUSE";
  const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
  playing = setInterval(tick, (reduce ? 900 : 520) / speed);
  render();
}

function openable(node) {
  const card = node instanceof Element ? node.closest(".card[data-candles]") : null;
  return card ? card.dataset.key : null;
}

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
  if (e.target === root || e.target.closest("[data-cs-close]")) close();
});
window.addEventListener("hashchange", () => {
  const k = location.hash.slice(1);
  if (document.querySelector(`.card[data-candles][data-key="${CSS.escape(k)}"]`)) open(k);
  else close();
});

root.querySelectorAll("[data-cs-step]").forEach((b) =>
  b.addEventListener("click", () => {
    stop();
    step = +b.dataset.csStep;
    root.querySelectorAll("[data-cs-step]").forEach((x) => x.setAttribute("aria-pressed", x === b));
    sel = null;
    load(false);
  }),
);
root.querySelectorAll("[data-cs-speed]").forEach((b) =>
  b.addEventListener("click", () => {
    speed = +b.dataset.csSpeed;
    root.querySelectorAll("[data-cs-speed]").forEach((x) => x.setAttribute("aria-pressed", x === b));
    if (playing) {
      stop();
      play();
    }
  }),
);
root.querySelectorAll("[data-cs-filter]").forEach((b) =>
  b.addEventListener("click", () => {
    filter = b.dataset.csFilter;
    root.querySelectorAll("[data-cs-filter]").forEach((x) => x.setAttribute("aria-pressed", x === b));
    render();
  }),
);
$("[data-cs-play]").addEventListener("click", play);
$("[data-cs-scrub]").addEventListener("input", (e) => {
  if (playing) stop();
  cur = +e.target.value;
  render();
});

svg.addEventListener("pointermove", (e) => {
  if (!view || !svg._geo) return;
  const r = svg.getBoundingClientRect();
  const slot = Math.floor((e.clientX - r.left - svg._geo.L) / svg._geo.cw);
  let best = null;
  for (let i = 0; i <= cur; i++) if (view.bars[i].slot <= slot) best = i;
  if (best !== hover) {
    hover = best;
    render();
  }
});
svg.addEventListener("pointerleave", (e) => {
  if (e.pointerType === "touch") return;
  hover = null;
  render();
});
box.addEventListener("keydown", (e) => {
  if (!view || (e.key !== "ArrowLeft" && e.key !== "ArrowRight")) return;
  e.preventDefault();
  hover = Math.max(0, Math.min(cur, (hover ?? cur) + (e.key === "ArrowLeft" ? -1 : 1)));
  render();
});
new ResizeObserver(() => !root.hidden && render()).observe(box);

// live.js fires this on every market frame, which is the strip's own clock.
document.addEventListener("dash:market", () => {
  if (!root.hidden && !playing && Date.now() - fetchedAt >= REFRESH_MS) load(true);
});

function mini(c) {
  if (c === "vwap" || c === "range") return `<span class="gl-line ${c}"></span>`;
  const w = 18 * c.length + 8;
  return (
    `<svg viewBox="0 0 ${w} 44" width="${w}" height="44" aria-hidden="true">` +
    c
      .map(([o, cl, l, h], k) => {
        const yy = (v) => 42 - v * 4;
        const xx = 10 + k * 18;
        const d = cl >= o ? "up" : "dn";
        return `<line x1="${xx}" x2="${xx}" y1="${yy(h)}" y2="${yy(l)}" class="wick ${d}"/><rect x="${xx - 5}" y="${yy(Math.max(o, cl))}" width="10" height="${Math.max(1.5, Math.abs(o - cl) * 4)}" class="body ${d}"/>`;
      })
      .join("") +
    "</svg>"
  );
}
$("[data-cs-gloss]").innerHTML = GLOSS.map(([t, d, c]) => `<div class="g">${mini(c)}<h4>${t}</h4><p>${d}</p></div>`).join("");

const start = location.hash.slice(1);
if (start && document.querySelector(`.card[data-candles][data-key="${CSS.escape(start)}"]`)) open(start);
