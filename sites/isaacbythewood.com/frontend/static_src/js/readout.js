// The visitor readout. Cloudflare's view of the request comes from
// /api/whoami, which is never cached, and the browser fills in the rest.

const browser = () => {
  const ua = navigator.userAgent;
  const pick = [
    [/Edg\/(\d+)/, "EDGE"],
    [/OPR\/(\d+)/, "OPERA"],
    [/Firefox\/(\d+)/, "FIREFOX"],
    [/Chrome\/(\d+)/, "CHROME"],
    [/Version\/(\d+).*Safari/, "SAFARI"],
  ];
  let name = "UNKNOWN";
  for (const [re, label] of pick) {
    const m = ua.match(re);
    if (m) {
      name = label + " " + m[1];
      break;
    }
  }
  const os = /Android/.test(ua) ? "ANDROID" : /iPhone|iPad/.test(ua) ? "IOS" : /Mac OS X/.test(ua) ? "MACOS" : /Windows/.test(ua) ? "WINDOWS" : /Linux/.test(ua) ? "LINUX" : "";
  return os ? name + " / " + os : name;
};

const coords = (lat, lon) => {
  if (!lat || !lon) return "";
  const a = Number(lat), b = Number(lon);
  return Math.abs(a).toFixed(1) + (a >= 0 ? "N " : "S ") + Math.abs(b).toFixed(1) + (b >= 0 ? "E" : "W");
};

const lines = (who) => {
  const place = [who.city, who.region, who.country].filter(Boolean).join(", ");
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const time = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return [
    ["ORIGIN", place.toUpperCase() || "UNKNOWN"],
    ["COORDS", coords(who.lat, who.lon) || "WITHHELD"],
    ["ADDRESS", who.ip || "WITHHELD"],
    ["CLIENT", browser()],
    ["SCREEN", screen.width + " x " + screen.height + " @" + (window.devicePixelRatio || 1) + "X"],
    ["LOCAL", time + " " + (who.tz || tz || "").toUpperCase()],
  ];
};

const typeInto = (el, text, delay, still) => {
  if (still) {
    el.textContent = text;
    return;
  }
  setTimeout(() => {
    let i = 0;
    const step = () => {
      i += 2;
      el.textContent = text.slice(0, i);
      if (i < text.length) requestAnimationFrame(step);
    };
    step();
  }, delay);
};

const esc = (t) => String(t).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// Rough ink, a noise mask that knocks holes in whatever it's applied to.
const ink = (id, seed) =>
  `<filter id="${id}"><feTurbulence type="fractalNoise" baseFrequency="0.85" numOctaves="2" seed="${seed}"/><feColorMatrix values="0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 -1.7 1.3"/><feComposite in="SourceGraphic" operator="in"/></filter>`;

const disc = (rim, centre) =>
  `<svg viewBox="0 0 200 200"><defs><path id="dt" d="M 30 100 A 70 70 0 0 1 170 100"/><path id="db" d="M 24 100 A 76 76 0 0 0 176 100"/>${ink("di", 3)}</defs>` +
  `<g filter="url(#di)" fill="#2b2622" stroke="#2b2622" font-family="IBM Plex Mono, monospace">` +
  `<circle cx="100" cy="100" r="90" fill="none" stroke-width="4"/><circle cx="100" cy="100" r="58" fill="none" stroke-width="2"/>` +
  `<text font-size="15" font-weight="600" letter-spacing="1.5" stroke="none"><textPath href="#dt" startOffset="50%" text-anchor="middle">VISITOR</textPath></text>` +
  `<text font-size="14" font-weight="500" letter-spacing="1.5" stroke="none"><textPath href="#db" startOffset="50%" text-anchor="middle">${esc(rim)}</textPath></text>` +
  `<path d="M100 64V136M64 100H136" fill="none" stroke-width="3"/><path d="M100 72 109 100 100 95 91 100Z" stroke="none"/>` +
  `<text x="100" y="128" text-anchor="middle" font-size="${centre.length > 7 ? 11 : 14}" font-weight="600" stroke="none">${esc(centre)}</text></g></svg>`;

const stamp = (when) =>
  `<svg viewBox="0 0 220 96"><defs>${ink("si", 11)}</defs><g filter="url(#si)" fill="#a3361f" stroke="#a3361f">` +
  `<rect x="4" y="4" width="212" height="88" rx="6" fill="none" stroke-width="4"/><rect x="12" y="12" width="196" height="72" rx="3" fill="none" stroke-width="1.5"/>` +
  `<text x="110" y="45" text-anchor="middle" font-family="Libre Franklin, sans-serif" font-weight="800" font-size="30" letter-spacing="4" stroke="none">RECEIVED</text>` +
  `<text x="110" y="70" text-anchor="middle" font-family="IBM Plex Mono, monospace" font-weight="600" font-size="13" letter-spacing="2" stroke="none">${esc(when)}</text></g></svg>`;

export const initReadout = async () => {
  const panel = document.querySelector("[data-readout]");
  const line = document.querySelector("[data-readout-line]");
  if (!panel && !line) return;

  let who = {};
  try {
    const res = await fetch("/api/whoami", { cache: "no-store" });
    if (res.ok) who = await res.json();
  } catch (e) {}
  const rows = lines(who);

  if (line) {
    const lead = document.createElement("i");
    lead.textContent = "And you, reading it from";
    line.replaceChildren(lead);
    [rows[0], rows[1], rows[3], rows[4]].forEach(([k, v]) => {
      const part = document.createElement("span");
      const key = document.createElement("b");
      key.textContent = k;
      part.append(key, v);
      line.append(part);
    });
  }
  if (!panel) return;

  const now = new Date();
  const short = now.toLocaleTimeString([], { hour: "numeric", minute: "2-digit", timeZoneName: "short" }).toUpperCase();
  const day = now.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" }).toUpperCase().replace(",", "");
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const list = panel.querySelector(".slip-lines");
  [rows[0], rows[2], rows[3], rows[4], ["LOCAL", short]].forEach(([k, v], i) => {
    const row = document.createElement("div");
    const dt = document.createElement("dt");
    const dd = document.createElement("dd");
    dt.textContent = k;
    row.append(dt, dd);
    list.appendChild(row);
    typeInto(dd, v, 350 + i * 150, still);
  });
  const rim = coords(who.lat, who.lon) || (who.country ? "COUNTRY " + who.country : "WITHHELD");
  panel.querySelector(".slip-disc").innerHTML = disc(rim, (who.city || who.country || "UNKNOWN").toUpperCase());
  panel.querySelector(".slip-stamp").innerHTML = stamp(day + " · " + short.replace(/\s[A-Z]+$/, ""));
  panel.hidden = false;
};
