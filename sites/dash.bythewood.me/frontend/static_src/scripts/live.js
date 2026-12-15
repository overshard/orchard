// The page is rendered once by Go and then patched from the state that arrives
// over /events. Both sides render the same JSON, so the markup built here has
// to match templates/home.html and partials.html.

import { notices } from "./notify.js";

const live = document.querySelector("[data-live]");
const liveLabel = document.querySelector("[data-live-label]");
const guardLine = document.querySelector("[data-guard-line]");

function connection(state, label) {
  if (!live) return;
  live.dataset.state = state;
  if (liveLabel) liveLabel.textContent = label;
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// Every link on this page points somewhere else, so they all get the same
// treatment rather than each caller remembering.
function link(href, className, text) {
  const a = el("a", className, text);
  a.href = href;
  a.rel = "noopener noreferrer";
  a.target = "_blank";
  return a;
}

// A line that opens the readout card on a tap or click, which tip.js fills from
// the row around it.
function cardLine(className, text) {
  const node = el("p", className, text);
  node.dataset.card = "";
  node.setAttribute("role", "button");
  node.tabIndex = 0;
  node.setAttribute("aria-controls", "tip");
  node.setAttribute("aria-expanded", "false");
  return node;
}

function goLink(href, label) {
  if (!href) return el("span", "go");
  const a = link(href, "go", "\u2197");
  a.setAttribute("aria-label", label);
  return a;
}

// Every frame carries the whole state, so without this a market poll every
// thirty seconds rebuilt the DOM of the weather, the earnings and the store
// listings too. Rebuilding a panel empties it for a moment before refilling it,
// which is the blank flash: the panel collapses to no height and comes back.
const rendered = new Map();

function changed(key, value) {
  const next = JSON.stringify(value ?? null);
  if (rendered.get(key) === next) return false;
  rendered.set(key, next);
  return true;
}

// setText writes only when the value actually differs, so an unchanged figure
// never touches the DOM and the browser never re-lays it out.
function setText(node, value) {
  if (!node) return false;
  const next = value === undefined || value === null ? "" : String(value);
  if (node.textContent === next) return false;
  node.textContent = next;
  return true;
}

function setAttr(node, name, value) {
  if (!node) return;
  const next = value === undefined || value === null ? "" : String(value);
  if (node.getAttribute(name) !== next) node.setAttribute(name, next);
}

const SVG = "http://www.w3.org/2000/svg";

function svg(tag, attrs) {
  const node = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  return node;
}

function sessionNode(spark) {
  return svg("rect", {
    class: "spark-session",
    x: spark.open,
    width: spark.bell - spark.open,
    y: 0,
    height: 32,
  });
}

function sparkNode(spark) {
  const root = svg("svg", {
    class: "spark",
    viewBox: "0 0 100 32",
    preserveAspectRatio: "none",
    "aria-hidden": "true",
    focusable: "false",
  });
  if (!spark || !spark.line) return root;

  if (spark.session) root.append(sessionNode(spark));
  root.append(svg("path", { class: "spark-area", d: spark.area }));
  if (spark.has_base) {
    root.append(
      svg("line", {
        class: "spark-base",
        x1: 0,
        x2: 100,
        y1: spark.baseline,
        y2: spark.baseline,
      }),
    );
  }
  root.append(svg("path", { class: "spark-line", d: spark.line }));
  if (spark.closed) {
    root.append(
      svg("line", { class: "spark-shut", x1: spark.span, x2: spark.span, y1: 0, y2: 32 }),
    );
  } else if (spark.partial) {
    root.append(
      svg("line", { class: "spark-now", x1: spark.span, x2: spark.span, y1: 0, y2: 32 }),
    );
  }
  return root;
}

function cardNode(card) {
  const article = el("article", "card");
  article.dataset.dir = card.direction || "flat";
  article.dataset.key = card.key;

  const header = el("header");
  header.append(el("h3", null, card.label));
  header.append(el("span", "sym", card.note || card.symbol));
  article.append(header);

  if (card.unavailable) {
    article.append(el("p", "price dim", "NO SIGNAL"));
    const move = el("p", "move");
    move.append(el("span", "pts", "—"));
    article.append(move);
  } else {
    const price = el("p", "price", card.price);
    price.dataset.price = "";
    article.append(price);

    const move = el("p", "move");
    move.append(el("span", "glyph"));
    move.append(el("span", "pts", card.change));
    move.append(el("span", "pct", card.percent));
    article.append(move);
  }

  article.append(sparkNode(card.spark));
  return article;
}

function flash(node) {
  node.classList.remove("tick");
  // Reading the layout restarts the animation on a node that is still mid
  // flash from the previous poll.
  void node.offsetWidth;
  node.classList.add("tick");
  node.addEventListener("animationend", () => node.classList.remove("tick"), {
    once: true,
  });
}

// patchCard writes the figures onto a card that is already on the page, so a
// card whose price did not move is left completely alone.
function patchCard(card, data) {
  card.dataset.dir = data.direction || "flat";

  setText(card.querySelector("h3"), data.label);
  setText(card.querySelector(".sym"), data.note || data.symbol);

  const price = card.querySelector("[data-price]");
  if (price && setText(price, data.price)) flash(price);

  setText(card.querySelector(".pts"), data.change);
  setText(card.querySelector(".pct"), data.percent);

  const spark = data.spark || {};

  // A card rendered before its session had two bars has an empty svg, and the
  // setAttr calls below only touch paths that already exist, so it would sit
  // there with a cursor and no line until a reload.
  const svgRoot = card.querySelector(".spark");
  if (!svgRoot) return;
  if (
    Boolean(spark.line) !== Boolean(svgRoot.querySelector(".spark-line")) ||
    Boolean(spark.line && spark.has_base) !== Boolean(svgRoot.querySelector(".spark-base")) ||
    Boolean(spark.line && spark.session) !== Boolean(svgRoot.querySelector(".spark-session"))
  ) {
    svgRoot.replaceWith(sparkNode(spark));
    return;
  }

  const band = card.querySelector(".spark-session");
  if (band && spark.session) {
    setAttr(band, "x", spark.open);
    setAttr(band, "width", spark.bell - spark.open);
  }
  setAttr(card.querySelector(".spark-area"), "d", spark.area);
  setAttr(card.querySelector(".spark-line"), "d", spark.line);

  const base = card.querySelector(".spark-base");
  if (base && spark.has_base) {
    setAttr(base, "y1", spark.baseline);
    setAttr(base, "y2", spark.baseline);
  }

  // The cursor appears when a session opens and goes when it fills the card, and
  // it swaps for the closed rule when that card's market shuts while the rest of
  // the strip keeps going, so both have to be added and removed rather than only
  // moved.
  const marker = (cls, make) => {
    let node = card.querySelector("." + cls);
    if (!node) {
      node = make();
      svgRoot.append(node);
    }
    return node;
  };
  const drop = (cls) => card.querySelector("." + cls)?.remove();

  if (spark.closed) {
    drop("spark-now");
    const shut = marker("spark-shut", () =>
      svg("line", { class: "spark-shut", y1: 0, y2: 32 }),
    );
    setAttr(shut, "x1", spark.span);
    setAttr(shut, "x2", spark.span);
    return;
  }

  drop("spark-shut");

  if (spark.partial) {
    const now = marker("spark-now", () =>
      svg("line", { class: "spark-now", y1: 0, y2: 32 }),
    );
    setAttr(now, "x1", spark.span);
    setAttr(now, "x2", spark.span);
  } else {
    drop("spark-now");
  }
}

// The cards are only rebuilt when the set of them changes, which happens at a
// session boundary when the strip swaps to futures and at no other time.
function patchCards(container, cards) {
  const existing = Array.from(container.children);
  const sameSet =
    existing.length === cards.length &&
    cards.every((c, i) => existing[i].dataset.key === c.key) &&
    cards.every((c, i) => Boolean(c.unavailable) === !existing[i].querySelector("[data-price]"));

  if (!sameSet) {
    container.replaceChildren(...cards.map(cardNode));
    return;
  }
  cards.forEach((c, i) => {
    if (!c.unavailable) patchCard(existing[i], c);
  });
}

// The tab carries the market, so a dash left open in another window still says
// what it is doing. The base wording comes off the body rather than being kept
// here as a second copy of a string the server already renders.
function setTabTitle(ticker) {
  const base = document.body.dataset.titleBase;
  if (!base) return;
  const next = ticker ? `${ticker} · ${base}` : base;
  if (document.title !== next) document.title = next;
}

function renderMarket(market) {
  if (!market) return;

  setTabTitle(market.ticker);

  const cards = document.querySelector("[data-market-cards]");
  if (cards && market.cards) patchCards(cards, market.cards);
  document.dispatchEvent(new CustomEvent("dash:market"));

  const session = document.querySelector(".markets .session");
  if (session) session.dataset.session = market.session || "";

  const badge = document.querySelector("[data-market-session]");
  if (badge) badge.textContent = market.session || "";

  const phase = document.querySelector("[data-market-phase]");
  if (phase) phase.textContent = market.phase || "";

  const drawdown = document.querySelector("[data-market-drawdown]");
  if (drawdown) drawdown.textContent = market.drawdown || "—";
}

// The news band always draws this many rows a panel, blank ones filling out a
// short list, so the three panels stay level. Same as storiesShown in Go.
const ROWS = 10;

function blankRows(have) {
  const out = [];
  for (let i = have; i < ROWS; i++) {
    const body = el("div", "body");
    body.append(el("span", "title", "\u00a0"), el("div", "meta", "\u00a0"));
    const li = el("li", "blank");
    li.append(el("span", "rank", "\u00a0"), body);
    out.push(li);
  }
  return out;
}

// The top block of a news band panel: a level line, the read, and its links.
function lede(level, head, text, links) {
  const box = el("div", "lede");
  if (level) box.dataset.level = level;
  const p = el("p", "head");
  p.append(...head);
  const txt = text ? cardLine("txt", text) : el("p", "txt none", "AWAITING READ");
  const meta = el("div", "meta");
  meta.append(...briefLinks(links));
  box.append(p, txt, meta);
  return box;
}

function storyNode(story, i) {
  const li = el("li");
  li.append(el("span", "rank", String(i + 1).padStart(2, "0")));

  const body = el("div", "body");
  body.append(cardLine("title", story.title));

  const meta = el("div", "meta");
  if (story.host) meta.append(el("span", "host", story.host));

  const pts = el("span", "pts", String(story.points));
  pts.append(el("span", "unit", "PTS"));
  meta.append(pts);

  const cmt = el("span", "cmt", String(story.count));
  cmt.dataset.href = story.comments;
  cmt.append(el("span", "unit", "CMT"));
  meta.append(cmt);

  if (story.age) meta.append(el("span", "age", story.age));

  body.append(meta);
  li.append(body, goLink(story.url, "Open article"));

  if (story.gist || story.read || (story.said && story.said.length)) {
    const talk = el("div", "talk");
    talk.hidden = true;
    if (story.gist) {
      const gist = el("p", "talk-gist", story.gist);
      gist.dataset.at = story.read_at || "";
      talk.append(gist);
    }
    if (story.read) {
      const read = el("p", "talk-read", story.read);
      read.dataset.at = story.read_at || "";
      talk.append(read);
    }
    for (const s of story.said || []) talk.append(el("p", "talk-said", s));
    li.append(talk);
  }
  return li;
}

function renderPulse(selector, pulse) {
  const host = document.querySelector(selector);
  if (!host) return;
  const head = [el("span", "lvl", (pulse && pulse.label) || "AWAITING FEED")];
  if (pulse && pulse.text) head.push(el("span", "spread", pulse.text));
  host.replaceChildren(lede(pulse && pulse.level, head, pulse && pulse.read, pulse && pulse.links));
}

function renderStories(selector, stories) {
  const host = document.querySelector(selector);
  if (!host) return;
  const list = el("ol", "rows stories");
  const shown = (stories || []).slice(0, ROWS);
  list.append(...shown.map(storyNode), ...blankRows(shown.length));
  host.replaceChildren(list);
}

function renderWeather(weather) {
  const host = document.querySelector("[data-weather]");
  if (!host || !weather) return;

  if (weather.unavailable) {
    host.replaceChildren(el("p", "dim", "NO SIGNAL"));
    return;
  }

  const temp = el("span", "temp", weather.temperature);
  temp.append(el("span", "deg", "°"));

  const cond = el("span", "cond");
  cond.append(el("span", "cond-label", weather.condition));
  cond.append(el("span", "cond-feels", `FEELS ${weather.feels}°`));

  const row = el("div", "temp-row");
  row.append(temp, cond);

  const range = el("span", "range");
  range.append(el("span", "hi", `${weather.high}°`));
  range.append(el("span", "lo", `${weather.low}°`));
  row.append(range);

  const now = el("div", "now-row");
  now.append(labelled("RAIN", weather.rain));
  now.append(labelled("WIND", weather.wind));

  host.replaceChildren(row, now);
  renderHours(weather);
  renderDaylight(weather);
}

// The next eight hours, which is the half of a forecast anyone acts on and the
// content that stops this panel padding four numbers out to fill its band.
function labelled(key, value) {
  const span = el("span");
  span.append(el("b", null, key));
  span.append(document.createTextNode(` ${value ?? "—"}`));
  return span;
}

// The next eight hours, each showing the chance of rain as a bar and again in
// figures. A curve was tried and is the wrong shape for a value that sits near
// zero most days: it drew a flat line under an empty box, and nothing on it said
// what was being measured.
function renderHours(weather) {
  const host = document.querySelector("[data-hours]");
  if (!host) return;

  const hours = weather.hours;
  if (!hours || hours.length === 0) {
    host.replaceChildren();
    return;
  }

  const head = el("div", "hours-head");
  head.append(el("span", "k", `NEXT ${hours.length} HOURS`));
  head.append(el("span", "v", "CHANCE OF RAIN"));

  // The bars share one plot so they share a floor and a half way rule. Eight
  // separate boxes gave eight nine pixel ticks and nothing to read against.
  const plot = el("div", "hour-plot");
  const cols = el("div", "hour-cols");

  for (const h of hours) {
    const wet = (h.rain || 0) >= 50 ? "yes" : "no";

    const bar = el("span", "hbar");
    bar.dataset.wet = wet;
    const fill = el("i");
    fill.style.height = `${h.rain || 0}%`;
    bar.append(fill);
    plot.append(bar);

    const col = el("div", "hour");
    col.dataset.warm = String(h.warm || 0);
    col.dataset.wet = wet;
    col.append(el("span", "hp", `${h.rain || 0}%`));
    col.append(el("span", "hv", `${h.temp}°`));
    col.append(el("span", "ht", h.label));
    cols.append(col);
  }

  host.replaceChildren(head, plot, cols);
}

function renderDaylight(weather) {
  const host = document.querySelector("[data-daylight]");
  if (!host) return;

  const known = Boolean(weather.sunrise && weather.sunset);
  host.hidden = !known;
  if (!known) return;

  const ends = host.querySelectorAll(".t");
  setText(ends[0], weather.sunrise);
  setText(ends[1], weather.sunset);

  const fill = host.querySelector(".track i");
  if (fill) fill.style.width = `${weather.day_percent || 0}%`;
}

// The air readout lives beside the weather but comes from its own polls, so it
// is patched separately and survives a weather frame that arrived without it.
function renderAir(weather, air) {
  const host = document.querySelector("[data-air]");
  if (!host) return;

  const gauge = (key, value, band, fill, level, known, note, off) => {
    const box = el("div", "gauge");
    box.dataset.level = String(level || 0);
    box.append(el("span", "gk", key));

    if (!known) {
      box.append(el("span", "gv dim", "—"));
      box.append(el("span", "gbar"));
      box.append(el("span", "gb", off ? "OFF SEASON" : "NO SIGNAL"));
      return box;
    }

    box.append(el("span", "gv", String(value)));
    const bar = el("span", "gbar");
    const inner = el("i");
    inner.style.width = `${fill || 0}%`;
    bar.append(inner);
    box.append(bar);
    box.append(el("span", "gb", band || ""));
    if (note) box.append(el("span", "gn", note));
    return box;
  };

  host.replaceChildren(
    gauge("UV", (weather && weather.uv) || "—", weather && weather.uv_state,
      weather && weather.uv_fill, weather && weather.uv_level, Boolean(weather)),
    gauge("AQI", air && air.aqi, air && air.aqi_state,
      air && air.aqi_fill, air && air.aqi_level, Boolean(air && air.known)),
    gauge("POLLEN", air && air.pollen, air && air.pollen_state,
      air && air.pollen_fill, air && air.pollen_level,
      Boolean(air && air.pollen_known), "", Boolean(air && air.pollen_off)),
  );
}

function renderSystems(systems) {
  const host = document.querySelector("[data-systems]");
  if (!host || !systems || !systems.rows) return;

  const existing = Array.from(host.children);
  const sameSet =
    existing.length === systems.rows.length &&
    systems.rows.every((r, i) => existing[i].querySelector(".name")?.textContent === r.label);

  if (sameSet) {
    systems.rows.forEach((r, i) => {
      const li = existing[i];
      li.dataset.state = r.state;
      setText(li.querySelector(".latency"), r.response || "—");

      const traffic = li.querySelector(".traffic");
      if (traffic) {
        traffic.dataset.level = String(r.level || 0);
        traffic.dataset.trend = r.trend || "";
      }

      const errors = li.querySelector(".errors");
      if (errors) {
        setText(errors, r.know_error ? `${r.errors}E` : "—");
        errors.dataset.any = r.know_error && r.errors > 0 ? "yes" : "no";
      }
    });
    renderSystemsSummary(systems);
    return;
  }

  host.replaceChildren(
    ...systems.rows.map((row) => {
      const li = el("li");
      li.dataset.state = row.state;
      li.append(el("span", "pip"));

      // Caddy has no public hostname of its own, so its row is a label rather
      // than a link.
      li.append(row.url ? link(row.url, "name", row.label) : el("span", "name", row.label));

      const traffic = el("span", "traffic");
      traffic.dataset.level = String(row.level || 0);
      traffic.dataset.trend = row.trend || "";
      if (row.know_traf) traffic.title = `${row.requests} requests`;
      for (let i = 0; i < 4; i++) traffic.append(el("i"));
      li.append(traffic);

      li.append(el("span", "bar"));
      const response = el("span", "latency", row.response || "—");
      response.title = "95th percentile response time over 24h";
      li.append(response);

      const errors = el("span", "errors", row.know_error ? `${row.errors}E` : "—");
      errors.dataset.any = row.know_error && row.errors > 0 ? "yes" : "no";
      li.append(errors);
      return li;
    }),
  );

  renderSystemsSummary(systems);
}

function renderSystemsSummary(systems) {
  setText(document.querySelector("[data-systems-summary]"), `${systems.up}/${systems.total} UP`);
}

// The status panel names any upstream currently shut off, so a panel that has
// stopped moving says why instead of just looking stale.
function renderGuard(guarded) {
  if (!guardLine) return;
  const open = guarded && guarded.length;
  guardLine.textContent = open ? `OPEN: ${guarded.join(" ").toUpperCase()}` : "NOMINAL";
  guardLine.dataset.open = open ? "yes" : "no";
}

function renderFooter(ahead, next) {
  const nextHost = document.querySelector("[data-next-brief]");
  if (nextHost && next) nextHost.textContent = next;
  const host = document.querySelector("[data-ahead]");
  if (!host) return;
  if (!ahead || !ahead.length) {
    host.replaceChildren();
    return;
  }
  host.replaceChildren(
    ...ahead.map((a) => {
      const ev = el("span", "ev");
      ev.append(el("b", null, a.label), ` ${a.when}`);
      return ev;
    }),
  );
}

function renderFeeds(feeds) {
  const host = document.querySelector("[data-feeds]");
  if (!host || !feeds) return;

  const existing = Array.from(host.children);
  const sameSet =
    existing.length === feeds.length &&
    feeds.every((f, i) => existing[i].querySelector(".name")?.textContent === f.name);

  if (sameSet) {
    feeds.forEach((f, i) => {
      const li = existing[i];
      li.dataset.state = f.state;
      setText(li.querySelector(".age"), f.age);

      const load = li.querySelector(".load");
      if (load) {
        setText(load, `${f.used}/${f.budget}`);
        load.dataset.hot = f.load >= 50 ? "yes" : "no";
      }
    });
    return;
  }

  host.replaceChildren(
    ...feeds.map((feed) => {
      const li = el("li");
      li.dataset.state = feed.state;
      li.append(el("span", "pip"));
      li.append(el("span", "name", feed.name));
      li.append(el("span", "bar"));
      li.append(el("span", "age", feed.age));

      const load = el("span", "load", `${feed.used}/${feed.budget}`);
      load.dataset.hot = feed.load >= 50 ? "yes" : "no";
      li.append(load);
      return li;
    }),
  );
}

function briefLinks(links) {
  return (links || []).map((l) => {
    const a = link(l.url, "src", l.source);
    if (l.title) a.dataset.tip = l.title;
    a.dataset.tipLabel = l.source;
    return a;
  });
}

function briefEmpty(brief) {
  if (brief && brief.status === "off") return el("p", "empty", "BRIEF OFF, NO MODEL KEY");
  return el("p", "empty", "AWAITING BRIEF");
}

function renderMarketBrief(brief) {
  const host = document.querySelector("[data-brief-markets]");
  if (!host) return;
  if (!brief || !brief.points || brief.points.length === 0) {
    host.replaceChildren(briefEmpty(brief));
    return;
  }
  const ul = el("ul", "brief-lines");
  for (const p of brief.points) {
    const li = el("li");
    const txt = el("span", "txt");
    if (p.lean) {
      const lean = el("span", "lean", p.move ? `${p.lean.toUpperCase()} ${p.move}` : `LEANS ${p.lean.toUpperCase()}`);
      lean.dataset.lean = p.lean;
      txt.append(lean, " ");
    }
    if (p.range) txt.append(el("span", "range", `VIX ${p.range}`), " ");
    if (p.calendar) txt.append(el("span", "cal", p.calendar), " ");
    txt.append(p.text || "");
    li.append(el("span", "tag", p.label || ""), txt);
    const srcs = el("span", "srcs");
    srcs.append(...briefLinks(p.links));
    li.append(srcs);
    ul.append(li);
  }
  const meta = el("p", "brief-meta", `${brief.title} BRIEF / COMPILED ${brief.compiled} / ${brief.stories} STORIES / CLAUDE HAIKU, MAY MISSTATE SOURCES / A LEAN IS A READ, NOT A FORECAST${brief.record ? ` / ${brief.record}` : ""}`);
  host.replaceChildren(ul, meta);
}

function renderNewsBrief(brief) {
  const host = document.querySelector("[data-news-brief]");
  const head = document.querySelector("[data-news-brief-meta]");
  if (!host) return;
  const points = ((brief && brief.points) || []).slice(0, ROWS);
  if (head) head.textContent = points.length ? `${brief.title} / ${brief.compiled}` : "";
  if (brief && brief.status === "off") {
    host.replaceChildren(briefEmpty(brief));
    return;
  }
  const read = points.length && brief.read;
  const top = read
    ? lede(read.level, [el("span", "lvl", read.label), el("span", "spread", read.spread), ...intensityStrip(brief.intensity)], read.text, read.links)
    : lede("", [el("span", "lvl", "AWAITING BRIEF")], "", []);
  const ol = el("ol", "rows brief");
  points.forEach((p, i) => {
    const li = el("li");
    const body = el("div", "body");
    body.append(cardLine("title", p.text));
    const meta = el("div", "meta");
    if (p.mark) meta.append(el("span", "mark", p.mark));
    meta.append(...briefLinks(p.links));
    if (p.coverage) meta.append(el("span", "cov", p.coverage));
    if (p.note) meta.append(el("span", "note", p.note));
    body.append(meta);
    const first = (p.links || [])[0];
    li.append(el("span", "rank", String(i + 1).padStart(2, "0")), body, goLink(first && first.url, first ? `Open ${first.source} article` : ""));
    if (p.gist || (p.timeline && p.timeline.length)) {
      const talk = el("div", "talk");
      talk.hidden = true;
      if (p.gist) talk.append(el("p", "talk-gist", p.gist));
      for (const step of p.timeline || []) {
        const s = el("p", "talk-step", step.text);
        s.dataset.day = step.day;
        talk.append(s);
      }
      li.append(talk);
    }
    ol.append(li);
  });
  ol.append(...blankRows(points.length));
  const foot = el("p", "footnote", `CLAUDE HAIKU, MAY MISSTATE SOURCES. ${(brief && brief.stories) || 0} STORIES, MOST IMPACT FIRST. L C R IS WHO CARRIED IT BY ALLSIDES LEAN.`);
  host.replaceChildren(top, ol, foot);
}

// Thirty days of how much of the news the top story had, as bars in TODAY's
// head line, so a big day reads against the month around it.
function intensityStrip(days) {
  if (!days || !days.length) return [];
  const strip = el("span", "intensity");
  strip.setAttribute("aria-label", `Top story's share of outlets, last ${days.length} days`);
  for (const d of days) {
    const bar = el("i");
    if (d.level) bar.dataset.level = d.level;
    bar.style.height = `${d.share}%`;
    bar.title = `${d.day} ${d.share}%`;
    strip.append(bar);
  }
  return [strip];
}

function renderConditions(signal) {
  if (!signal) return;

  const headline = document.querySelector("[data-signal-headline]");
  if (headline) {
    headline.textContent = signal.headline || "";
    headline.dataset.level = signal.level || "calm";
  }

  const host = document.querySelector("[data-conditions]");
  if (!host || !signal.conditions) return;

  host.replaceChildren(
    ...signal.conditions.map((c) => {
      const li = el("li");
      li.dataset.state = c.state || "calm";
      li.append(el("span", "k", c.label));
      li.append(el("span", "v", c.value));
      li.append(el("span", "n", c.note));

      const meter = el("span", "meter");
      const fill = el("i", "fill");
      fill.style.width = `${c.fill || 0}%`;
      meter.append(fill);
      for (const at of c.ticks || []) {
        const tick = el("i", "tick");
        tick.style.left = `${at}%`;
        meter.append(tick);
      }
      li.append(meter);
      return li;
    }),
  );
}

function renderRates(rates) {
  const host = document.querySelector("[data-rates]");
  if (!host || !rates || !rates.rows) return;

  host.replaceChildren(
    ...rates.rows.map((r) => {
      const li = el("li");
      li.dataset.dir = r.direction || "flat";
      li.append(el("span", "k", r.label));
      li.append(el("span", "v", r.unavailable ? "—" : r.yield));

      const scale = el("span", "scale");
      const fill = el("i");
      fill.style.width = `${r.fill || 0}%`;
      scale.append(fill);
      li.append(scale);

      li.append(el("span", "d", r.change || ""));
      return li;
    }),
  );

  const curve = document.querySelector("[data-curve]");
  if (curve) {
    curve.textContent = rates.curve || "—";
    const wrap = curve.closest("[data-curve-state]");
    if (wrap) wrap.dataset.curveState = rates.curve_state || "";
  }
  setText(document.querySelector("[data-curve-shape]"), rates.shape || "");
}

function renderSectors(sectors) {
  const host = document.querySelector("[data-sectors]");
  if (!host || !sectors) return;

  host.replaceChildren(
    ...sectors.map((c) => {
      const cell = el("div", "cell");
      cell.dataset.dir = c.direction || "flat";
      cell.dataset.heat = String(c.heat || 0);
      if (c.benchmark) cell.dataset.benchmark = "yes";
      cell.append(el("span", "s", c.label));
      cell.append(el("span", "p", c.unavailable ? "—" : c.percent));
      return cell;
    }),
  );
}

function renderEarnings(earnings) {
  const host = document.querySelector("[data-earnings]");
  if (!host) return;

  const reported = (earnings && earnings.reported) || [];
  const upcoming = (earnings && earnings.upcoming) || [];

  if (reported.length === 0 && upcoming.length === 0) {
    host.replaceChildren(el("li", "empty", "NOTHING MAJOR SCHEDULED"));
    return;
  }

  host.replaceChildren(...reported.map(reportedRow), ...upcoming.map(upcomingRow));
}

function reportedRow(r) {
  const li = el("li", "done");
  if (r.dir) li.dataset.dir = r.dir;
  li.append(el("span", "tkr", r.symbol));
  li.append(el("span", "co", r.name));
  li.append(el("span", "move", r.move));

  const detail = el("span", "detail");
  const call = el("b", null, r.verdict);
  call.dataset.verdict = r.verdict;
  detail.append(call);
  detail.append(el("span", "figs", r.actual ? `${r.actual} v ${r.forecast}` : r.est ? `EST ${r.est}` : ""));
  detail.append(el("span", "on", r.day));
  if (r.note) detail.append(el("span", "note", r.note));
  li.append(detail);
  return li;
}

function upcomingRow(r) {
  const li = el("li", "next");
  li.append(el("span", "tkr", r.symbol));
  li.append(el("span", "co", r.name));

  const day = el("span", "day", r.day);
  if (r.when) {
    day.append(document.createTextNode(" "));
    day.append(el("span", "when", r.when));
  }
  li.append(day);

  const detail = el("span", "detail");
  detail.append(el("span", "figs", `EST ${r.est}`));
  if (r.ests) detail.append(el("span", "on", `${r.ests} ESTS`));
  li.append(detail);
  return li;
}

function alertMeta(key, value, className) {
  const m = el("span", className ? `m ${className}` : "m");
  m.append(el("span", "k", key));
  m.append(el("span", "v", value));
  return m;
}

// How long is left is the figure a person actually wants off a warning, and a
// server polling the NWS every ten minutes cannot say it without being ten
// minutes wrong, so it is computed here and nowhere else.
function tickAlerts() {
  const now = Date.now() / 1000;
  document.querySelectorAll("[data-alert-left]").forEach((node) => {
    const ends = Number(node.dataset.ends);
    const val = node.querySelector(".v");
    const secs = ends - now;
    if (!ends || !val || secs <= 0) {
      node.hidden = true;
      return;
    }
    const hours = Math.floor(secs / 3600);
    const mins = Math.floor((secs % 3600) / 60);
    setText(val, hours > 0 ? `${hours}H ${mins}M` : `${mins}M`);
    node.hidden = false;
  });
}

// Absent entirely when nothing is active, because a permanent "all clear" row
// trains you to stop seeing the space it sits in.
function renderAlerts(alerts, advisories) {
  const host = document.querySelector("[data-alerts]");
  if (!host) return;

  const exploited = ((advisories && advisories.rows) || []).filter(hostBanner).map(advisoryBanner);
  if ((!alerts || alerts.length === 0) && !exploited.length) {
    host.replaceChildren();
    return;
  }

  host.replaceChildren(
    ...(alerts || []).map((a) => {
      const div = el("div", "alert");
      div.dataset.severity = a.severity || "";
      div.dataset.urgency = a.urgency || "";

      const head = el("div", "alert-head");
      head.append(el("span", "pip"));
      head.append(el("span", "ev", a.event));
      if (a.severity) head.append(el("span", "sev", a.severity));
      div.append(head);

      if (a.headline) div.append(el("p", "hl", a.headline));

      const meta = el("div", "alert-meta");
      if (a.area) meta.append(alertMeta("AREA", a.area));
      if (a.starts) meta.append(alertMeta("FROM", a.starts));
      if (a.until) meta.append(alertMeta("UNTIL", a.until));
      if (a.until_unix) {
        const left = alertMeta("LEFT", "", "left");
        left.dataset.alertLeft = "";
        left.dataset.ends = a.until_unix;
        left.hidden = true;
        meta.append(left);
      }
      if (a.office) meta.append(alertMeta("NWS", a.office));
      div.append(meta);

      return div;
    }),
    ...exploited,
  );

  tickAlerts();
}

// Nothing at all while he's offline, the same as the alerts above it.
function renderOnAir(o) {
  const host = document.querySelector("[data-onair]");
  if (!host) return;

  if (!o || !o.live) {
    host.replaceChildren();
    return;
  }

  const a = link(o.url, "onair");
  a.title = o.title || "";

  const head = el("span", "onair-head");
  head.append(el("span", "pip"));
  head.append(el("span", "who", o.name));
  head.append(el("span", "chip", `LIVE ON ${o.platform}`));
  a.append(head);

  if (o.title) a.append(el("span", "ttl", o.title));

  const meta = el("span", "onair-meta");
  if (o.game) meta.append(alertMeta("PLAYING", o.game));
  if (o.viewers) meta.append(alertMeta("WATCHING", o.viewers));
  if (o.since) meta.append(alertMeta("SINCE", o.since));
  a.append(meta);

  host.replaceChildren(a);
}

const WEEK = ["MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"];

function airRow(key, value, title) {
  const li = el("li");
  li.append(el("span", "k", key));
  li.append(el("span", "bar"));
  const v = el("span", "v", value || "—");
  if (title !== undefined) v.title = title;
  li.append(v);
  return li;
}

// The ON AIR panel, drawn from the whole of the onair slice since whether he is
// on comes from the banner's poll and everything else from the archive.
function renderBroadcasts(o) {
  const host = document.querySelector("[data-broadcasts]");
  if (!host) return;
  const b = (o && o.broadcasts) || {};
  const next = b.next || {};
  const last = b.last || {};

  const rows = el("ul", "air-rows");

  const who = el("li", "air-who");
  who.dataset.state = o && o.live ? "live" : "off";
  who.append(el("span", "pip"));
  who.append(link("https://www.twitch.tv/theburntpeanut", "k", "THEBURNTPEANUT"));
  who.append(el("span", "bar"));
  who.append(el("span", "v", o && o.live ? "LIVE" : "OFF AIR"));
  rows.append(who);

  const nextRow = airRow("NEXT", next.at, next.title || "");
  if (next.kind) {
    const tag = el("span", "tag", next.kind === "scheduled" ? "SCHEDULED" : "GUESS");
    tag.dataset.kind = next.kind;
    nextRow.append(tag);
  }
  rows.append(nextRow);

  const usual = airRow("USUAL", b.usual_start);
  const week = el("span", "week");
  const days = b.usual_days || [];
  for (const d of WEEK) {
    const i = el("i", null, d[0]);
    i.dataset.on = days.includes(d) ? "yes" : "no";
    i.title = d;
    week.append(i);
  }
  usual.append(week);
  rows.append(usual);

  const lastRow = airRow(last.live ? "NOW" : "LAST", last.start, last.title || "");
  if (last.ran) lastRow.append(el("span", "n", last.ran));
  rows.append(lastRow);

  const strip = b.days || [];
  if (strip.length === 0) {
    host.replaceChildren(rows, el("p", "empty", "AWAITING ARCHIVE"));
    return;
  }

  const wrap = el("div", "air-days");
  const head = el("div", "air-head");
  head.append(el("span", "k", `LAST ${strip.length} DAYS`));
  head.append(el("span", "v", "HOURS ON AIR"));
  wrap.append(head);

  const plot = el("div", "air-plot");
  const cols = el("div", "air-cols");
  for (const d of strip) {
    const today = d.today ? "yes" : "no";
    const bar = el("span", "abar");
    bar.dataset.today = today;
    bar.title = `${d.day} ${d.date} · ${d.hours}H`;
    const fill = el("i");
    fill.style.height = `${d.fill || 0}%`;
    bar.append(fill);
    plot.append(bar);

    const letter = el("span", null, d.day[0]);
    letter.dataset.today = today;
    cols.append(letter);
  }
  wrap.append(plot, cols);

  host.replaceChildren(rows, wrap);
}

function renderSteam(games) {
  const host = document.querySelector("[data-steam]");
  if (!host) return;

  if (!games || games.length === 0) {
    host.replaceChildren(el("li", "empty", "AWAITING STORE"));
    return;
  }

  host.replaceChildren(
    ...games.map((g) => {
      const li = el("li");
      li.append(link(g.url, null, g.name));

      const price = el("span", "pr");
      if (g.discount > 0) {
        price.append(el("span", "disc", `-${g.discount}%`));
        price.append(document.createTextNode(" "));
      }
      price.append(document.createTextNode(g.price));
      li.append(price);

      if (g.reviewed) {
        const rating = el("span", "rating");
        rating.dataset.band = reviewBand(g.rating);
        rating.title = g.verdict || "";
        rating.append(el("span", "pct", `${g.rating}%`));
        const track = el("span", "track");
        const bar = el("i");
        bar.style.width = `${g.rating}%`;
        track.append(bar);
        rating.append(track);
        rating.append(el("span", "n", g.reviews || ""));
        li.append(rating);
      }

      const meta = el("span", "meta");
      for (const tag of g.tags || []) meta.append(el("span", "tag", tag));
      if (g.players) meta.append(el("span", "players", `${g.players} PLAYING`));
      li.append(meta);

      return li;
    }),
  );
}

// Valve's own review bands, kept in step with the band function the server
// template uses so a row rendered here and a row rendered there match.
function reviewBand(pct) {
  if (pct >= 80) return "good";
  if (pct >= 70) return "mixed";
  if (pct >= 40) return "poor";
  return "bad";
}

function renderOutlook(outlook) {
  const host = document.querySelector("[data-outlook]");
  if (!host) return;

  const days = outlook && outlook.days;
  if (!days || days.length === 0) {
    host.replaceChildren(el("li", "empty", "AWAITING FORECAST"));
    return;
  }

  host.replaceChildren(
    ...days.map((d) => {
      const li = el("li");
      li.dataset.verdict = d.verdict;

      const head = el("div", "head");
      head.append(el("span", "d", `${d.day} ${d.date}`));

      const temps = el("span", "temps");
      temps.append(document.createTextNode(`${d.high}°`));
      temps.append(el("i", null, "/"));
      temps.append(document.createTextNode(`${d.low}°`));
      head.append(temps);

      head.append(el("span", "v", d.verdict));
      li.append(head);

      const factors = el("div", "factors");
      for (const f of d.factors || []) {
        const factor = el("div", "factor");
        factor.dataset.score = String(f.score);
        factor.append(el("span", "fk", f.label));
        factor.append(el("span", "fbar"));
        factor.append(el("span", "fv", f.value));
        factor.append(el("span", "fd", f.detail));
        factors.append(factor);
      }
      li.append(factors);

      return li;
    }),
  );
}

function renderStreaming(titles) {
  const host = document.querySelector("[data-streaming]");
  if (!host) return;

  if (!titles || titles.length === 0) {
    host.replaceChildren(el("li", "empty", "AWAITING LISTINGS"));
    return;
  }

  host.replaceChildren(
    ...titles.map((t) => {
      const li = el("li");
      li.append(t.url ? link(t.url, "name", t.name) : el("span", "name", t.name));
      li.append(el("span", "svc", t.provider));

      const rating = el("span", "rating");
      rating.dataset.band = t.score_band || "";
      rating.append(el("span", "pct", `${t.score}%`));
      const track = el("span", "track");
      const bar = el("i");
      bar.style.width = `${t.score}%`;
      track.append(bar);
      rating.append(track);
      rating.append(el("span", "n", t.score_from || ""));
      li.append(rating);

      const meta = el("span", "meta");
      meta.append(el("span", "kind", t.year ? `${t.kind} ${t.year}` : t.kind));

      const imdb = el("span", "score imdb", `IMDB ${t.imdb}`);
      imdb.dataset.grade = t.imdb_state || "";
      meta.append(imdb);

      if (t.tomato) {
        const rt = el("span", "score rt", `RT ${t.tomato}`);
        rt.dataset.grade = t.tomato_state || "";
        meta.append(rt);
      }
      li.append(meta);

      return li;
    }),
  );
}

// Every frame carries the whole state, so without the changed() gate a market
// poll every thirty seconds rebuilds the weather, the earnings and the store
// listings too, and a panel that is rebuilt collapses to no height for a moment
// before it refills. Each renderer is handed only its own slice, so comparing
// that slice is enough to know whether the panel can be left alone.
function advisoryNode(a) {
  const li = el("li");
  li.dataset.state = a.state;
  const act = el("span", "act", a.status);
  if (a.note) act.append(el("small", "", a.note));
  li.append(act);
  li.append(el("span", "prod", a.product));
  const what = el("span", "what");
  const t = link(a.url, "t", a.title);
  t.title = a.title;
  what.append(t);
  const meta = el("span", "m");
  const tag = el("span", "tag", a.tag);
  tag.dataset.k = (a.tag || "").toLowerCase();
  meta.append(tag);
  for (const v of [a.id, a.source, a.age, a.detail]) if (v) meta.append(el("span", "", v));
  what.append(meta);
  li.append(what);
  return li;
}

// The same split and fold as todoAdvisories and handledAdvisories in Go, done
// again here since the signed in overlay can move a row either way.
const wantsDoing = (r) => r.state === "open" || r.state === "check";
const joinSome = (sep, ...parts) => parts.filter((p) => p && p.trim()).join(sep);

function handledGroups(rows) {
  const groups = new Map();
  for (const r of rows) {
    if (wantsDoing(r)) continue;
    if (!groups.has(r.product)) groups.set(r.product, []);
    groups.get(r.product).push(r);
  }
  return [...groups].map(([product, list]) => {
    const first = list[0];
    const same = list.every((r) => r.status === first.status);
    const sameState = list.every((r) => r.state === first.state);
    const g = { product, rows: list, state: sameState ? first.state : "fixed" };
    if (list.length === 1) {
      g.status = first.status;
      g.summary = joinSome(" / ", first.title, first.note, first.age);
    } else if (same) {
      g.status = `${list.length} ${first.status}`;
      g.summary = joinSome(" / ", `NEWEST ${first.note || ""}`, first.age);
    } else {
      g.status = `${list.length} HANDLED`;
      g.summary = joinSome(" / ", `NEWEST ${first.status} ${first.note || ""}`, first.age);
    }
    return g;
  });
}

function groupNode(g) {
  const li = el("li");
  const details = el("details");
  const summary = el("summary");
  const st = el("span", "st", g.status);
  st.dataset.s = g.state;
  summary.append(st, el("span", "prod", g.product), el("span", "sum", g.summary));
  const chev = el("span", "chev");
  chev.setAttribute("aria-hidden", "true");
  summary.append(chev);
  details.append(summary);
  const inner = el("ul", "inner");
  for (const r of g.rows) {
    const item = el("li");
    item.append(link(r.url, "", r.title));
    const bits = [r.tag, r.id, r.source, r.age, r.detail, joinSome(" ", r.status, r.note)].filter(Boolean);
    item.append(el("span", "m", bits.join(" / ")));
    inner.append(item);
  }
  details.append(inner);
  li.append(details);
  return li;
}

function groupHead(text) {
  const h = el("div", "adv-h");
  h.append(el("span", "", text), el("span", "rule"));
  return h;
}

function advisoryBanner(a) {
  const div = el("div", "alert advisory");
  div.dataset.severity = "severe";
  const head = el("div", "alert-head");
  head.append(el("span", "pip"));
  head.append(el("span", "ev", `EXPLOITED: ${a.product}`));
  head.append(el("span", "sev", a.source));
  div.append(head);
  const hl = el("p", "hl");
  hl.append(link(a.url, "", a.title));
  div.append(hl);
  const meta = el("div", "alert-meta");
  meta.append(alertMeta("ID", a.id));
  meta.append(alertMeta("ADDED", a.added));
  meta.append(alertMeta("DO", a.note ? `${a.status} / ${a.note}` : a.status));
  div.append(meta);
  return div;
}

// What the VPS itself has comes from /api/host and only for a signed in
// browser, laid over the public rows, since the page is public and cached.
let hostCheck = null;
let lastAdvisories = null;
let lastState = null;

function withHost(rows) {
  if (!hostCheck) return rows;
  const verdicts = hostCheck.verdicts || {};
  return [...(hostCheck.extra || []), ...rows.map((r) => (verdicts[r.id] ? { ...r, ...verdicts[r.id] } : r))];
}

function hostBanner(a) {
  return a.banner && !(hostCheck && hostCheck.verdicts && hostCheck.verdicts[a.id]?.state === "patched");
}

async function loadHostCheck() {
  try {
    const res = await fetch("/api/host", { credentials: "same-origin", cache: "no-store" });
    if (!res.ok) return;
    hostCheck = await res.json();
    if (lastState) {
      rendered.delete("alerts");
      rendered.delete("advisories");
      rendered.delete("verdict");
      render(lastState);
    }
  } catch {
    // Signed out or offline, and the public rows already say everything else.
  }
}

function renderAdvisories(adv) {
  if (!adv) return;
  if (lastAdvisories?.checked !== adv.checked && lastAdvisories) loadHostCheck();
  lastAdvisories = adv;
  const rows = withHost(adv.rows || []);
  const host = document.querySelector("[data-advisories]");
  if (host) {
    const todo = rows.filter(wantsDoing);
    const done = handledGroups(rows);
    const nodes = [];
    if (todo.length) {
      const ul = el("ul", "todo");
      ul.append(...todo.map(advisoryNode));
      nodes.push(groupHead("TO DO"), ul);
    }
    if (done.length) {
      const ul = el("ul", "done");
      ul.append(...done.map(groupNode));
      nodes.push(groupHead(`HANDLED / ${done.length} ${done.length === 1 ? "PRODUCT" : "PRODUCTS"}`), ul);
    }
    if (!rows.length) nodes.push(el("p", "empty", adv.checked ? "NOTHING EXPLOITED OR CRITICAL IN 30 DAYS" : "AWAITING FIRST CHECK"));
    host.replaceChildren(...nodes);
  }
  if (adv.checked) {
    const act = rows.filter(wantsDoing).length;
    setText(document.querySelector("[data-advisories-meta]"), `${act ? `${act} TO DO` : "NOTHING TO DO"} / ${rows.length} IN 30D`);
    const note = document.querySelector("[data-advisories-note]");
    if (note) {
      note.replaceChildren(
        `EXPLOITED, CRITICAL OR HIGH ON THE WATCHLIST, LAST 30 DAYS. ${adv.kev_added} KEV ADDS IN 30D, ${adv.kev_kept} ON THE WATCHLIST. KEV / DEBIAN / OSV / GHSA / MOZILLA, CHECKED ${adv.checked}.`,
      );
      if (adv.next_patch) {
        note.append(" ");
        note.append(el("span", "next", `NEXT PATCH TUESDAY ${adv.next_patch}`));
      }
    }
  }
}

function incidentChip(r) {
  if (r.state === "hit") return "AFFECTED";
  if (r.state === "unknown") return "NO ANSWER";
  return "CLEAR";
}

function incidentHistory(r) {
  const n = (r.days || []).length;
  if (!n) return "";
  if (r.last_hit === -1) return `NO HITS IN ${n}D`;
  const last = r.last_hit === 0 ? "LAST HIT TODAY" : `LAST HIT ${r.last_hit}D AGO`;
  return `${last} / ${r.hits} OF ${n} DAYS`;
}

function renderIncidents(rows) {
  const host = document.querySelector("[data-incidents]");
  if (!host || !rows) return;
  host.replaceChildren(
    ...rows.map((r) => {
      const tile = el("div", "prov");
      tile.dataset.state = r.state;
      const top = el("div", "prov-top");
      top.append(el("span", "pip"), el("span", "name", r.name), el("span", "chip", incidentChip(r)));
      tile.append(top);
      const line = el("div", "prov-line");
      if (r.state !== "ok") line.append(r.url ? link(r.url, "", r.text) : el("span", "", r.text));
      line.append(el("span", "hist", incidentHistory(r)));
      tile.append(line);
      if (r.days && r.days.length) {
        const strip = el("div", "strip");
        strip.setAttribute("aria-label", `Last ${r.days.length} days`);
        r.days.forEach((d, i) => {
          const cell = el("i");
          cell.dataset.d = d;
          if (r.notes && r.notes[i]) cell.title = r.notes[i];
          strip.append(cell);
        });
        const axis = el("div", "axis");
        axis.append(el("span", "", `${r.days.length}D AGO`), el("span", "", "TODAY"));
        tile.append(strip, axis);
      }
      return tile;
    }),
  );
}

// The same verdict as securityVerdict in Go, over the overlaid rows.
function renderVerdict(adv, incidents) {
  const host = document.querySelector("[data-security-verdict]");
  if (!host || !adv) return;
  let state = "ok";
  let head = "AWAITING FIRST CHECK";
  const say = [];
  if (!adv.checked) {
    state = "wait";
    say.push("ADVISORIES AND STATUS PAGES ARE BEING READ");
  } else {
    const todo = withHost(adv.rows || []).filter(wantsDoing);
    const hit = (incidents || []).filter((r) => r.state === "hit");
    const heads = [];
    if (hit.length) {
      state = "warn";
      heads.push(`${hit.length} ${hit.length === 1 ? "OUTAGE" : "OUTAGES"}`);
      for (const r of hit) say.push(`${r.name}: ${r.text}`);
    }
    if (todo.length) {
      if (state === "ok") state = "warn";
      heads.push(`${todo.length} TO DO`);
      todo.forEach((r, i) => {
        if (r.state === "open") state = "down";
        if (i < 2) say.push(joinSome(", ", r.product, r.tag, r.note || r.status));
      });
      if (todo.length > 2) say.push(`AND ${todo.length - 2} MORE`);
    }
    head = heads.length ? heads.join(" / ") : "NOTHING TO DO";
    if (!heads.length) say.push("NOTHING ON THE WATCHLIST WANTS DOING");
    if (!hit.length) say.push("PROVIDERS CLEAR FOR THIS SETUP");
  }
  host.dataset.v = state;
  const sayNode = el("span", "v-say");
  say.forEach((part, i) => {
    if (i) sayNode.append(el("em", "", " / "));
    sayNode.append(part);
  });
  const when = adv.checked ? `CHECKED ${adv.checked}${hostCheck ? " / HOST CHECKED" : ""}` : "";
  host.replaceChildren(el("span", "v-head", head), sayNode, el("span", "v-when", when));
}

function dayPartNode(p) {
  const li = el("li");
  li.dataset.level = p.level;
  li.append(el("span", "k", p.key), el("span", "wt", `${p.weight}%`));
  const meter = el("span", "meter");
  const fill = el("i", "fill");
  fill.style.width = `${p.score}%`;
  const tick = el("i", "tick");
  tick.style.left = "50%";
  meter.append(fill, tick);
  const why = el("span", "why");
  if (p.signals && p.signals.length) {
    for (const sig of p.signals) {
      const chip = el("span", "sig", `${sig.label} `);
      chip.dataset.d = sig.delta > 0 ? "up" : sig.delta < 0 ? "down" : "flat";
      chip.append(el("b", "", sig.delta > 0 ? `+${sig.delta}` : String(sig.delta)));
      why.append(chip);
    }
  } else {
    why.textContent = p.why || "";
  }
  li.append(meter, el("span", "v", p.known ? String(p.score) : "\u2014"), why);
  return li;
}

function renderDay(day) {
  if (!day) return;
  const score = day.known ? String(day.score) : "\u2014";

  const readout = document.querySelector("[data-day-readout]");
  if (readout) {
    readout.dataset.level = day.level;
    setText(readout.querySelector("[data-day-score]"), score);
    setText(readout.querySelector("[data-day-label]"), day.label);
  }

  const panel = document.querySelector('[data-panel="day"]');
  if (!panel) return;
  panel.dataset.level = day.level;
  setText(panel.querySelector("[data-day-date]"), `${day.date} / NEW YORK`);
  setText(panel.querySelector("[data-day-band]"), day.label);
  setText(panel.querySelector("[data-day-verdict]"), day.verdict);

  const flag = panel.querySelector("[data-day-flag]");
  if (flag) {
    setText(flag, day.flag || "");
    flag.hidden = !day.flag;
  }

  const gauge = panel.querySelector("[data-day-gauge] svg");
  if (gauge) {
    setAttr(gauge.querySelector(".arc"), "stroke-dasharray", `${day.score} 100`);
    setText(gauge.querySelector(".num"), score);
    setAttr(gauge, "aria-label", day.known ? `Day score ${day.score} of 100, ${day.label}` : "Day score waiting");
  }

  panel.querySelector("[data-day-parts]")?.replaceChildren(...(day.parts || []).map(dayPartNode));

  const hist = panel.querySelector("[data-day-history]");
  if (hist) {
    hist.replaceChildren(
      ...(day.history || []).map((d) => {
        const bar = el("i");
        bar.dataset.level = d.level || "";
        bar.style.height = `${d.score}%`;
        bar.title = d.level ? `${d.day} ${d.score}` : `${d.day} NO SCORE`;
        return bar;
      }),
    );
  }
}

function render(state) {
  lastState = state;
  // First, so a panel that throws on a frame cannot swallow a warning.
  notices(state.notices);
  if (changed("market", state.market)) renderMarket(state.market);
  if (changed("signal", state.signal)) renderConditions(state.signal);
  if (changed("rates", state.rates)) renderRates(state.rates);
  if (changed("sectors", state.sectors)) renderSectors(state.sectors);
  if (changed("earnings", state.earnings)) renderEarnings(state.earnings);
  if (changed("alerts", [state.alerts, state.advisories])) renderAlerts(state.alerts, state.advisories);
  if (changed("onair", state.onair)) {
    renderOnAir(state.onair);
    renderBroadcasts(state.onair);
  }
  if (changed("outlook", state.outlook)) renderOutlook(state.outlook);
  if (changed("steam", state.steam)) renderSteam(state.steam);
  if (changed("brief-markets", state.briefs && state.briefs.markets)) renderMarketBrief(state.briefs && state.briefs.markets);
  if (changed("brief-news", state.briefs && state.briefs.news)) renderNewsBrief(state.briefs && state.briefs.news);
  if (changed("feeds", state.feeds)) renderFeeds(state.feeds);
  if (changed("advisories", state.advisories)) renderAdvisories(state.advisories);
  if (changed("incidents", state.incidents)) renderIncidents(state.incidents);
  if (changed("verdict", [state.advisories, state.incidents])) renderVerdict(state.advisories, state.incidents);
  if (changed("hn", state.hn)) renderStories("[data-hn]", state.hn);
  if (changed("lobsters", state.lobsters)) renderStories("[data-lobsters]", state.lobsters);
  if (changed("hn_pulse", state.hn_pulse)) renderPulse("[data-hn-pulse]", state.hn_pulse);
  if (changed("lobsters_pulse", state.lobsters_pulse)) renderPulse("[data-lobsters-pulse]", state.lobsters_pulse);
  if (changed("weather", state.weather)) renderWeather(state.weather);
  // Two figures in this bank come from the weather poll and three from the air
  // poll, so it has to redraw when either moves.
  if (changed("air", [state.weather, state.air])) renderAir(state.weather, state.air);
  if (changed("systems", state.systems)) renderSystems(state.systems);
  if (changed("guarded", state.guarded)) renderGuard(state.guarded);
  if (changed("footer", [state.ahead, state.next_brief])) renderFooter(state.ahead, state.next_brief);
  if (changed("day", state.day)) renderDay(state.day);
}

// EventSource reconnects on its own, but only for a clean disconnect. An error
// that closes the stream is ours to retry, so the backoff doubles up to a
// minute rather than hammering a server that may be mid-deploy.
loadHostCheck();

let backoff = 1000;
const maxBackoff = 60000;

function connect() {
  const source = new EventSource("/events");

  source.onopen = () => {
    backoff = 1000;
    connection("live", "LIVE");
  };

  source.onmessage = (event) => {
    try {
      render(JSON.parse(event.data));
      connection("live", "LIVE");
    } catch (err) {
      // A frame that will not parse is not a reason to tear down a working
      // connection, so this keeps the last good render and waits for the next.
      console.error("dash: bad frame", err);
    }
  };

  source.onerror = () => {
    source.close();
    connection("down", "RETRY");
    setTimeout(connect, backoff);
    backoff = Math.min(backoff * 2, maxBackoff);
  };
}

connect();

// The server renders the first frame, so the countdown has to start without
// waiting on the stream.
tickAlerts();
setInterval(tickAlerts, 30000);
