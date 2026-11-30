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
    line.textContent = "YOU · " + [rows[0][1], rows[3][1], rows[4][1]].join(" · ");
  }
  if (!panel) return;

  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const list = panel.querySelector(".readout-lines");
  rows.forEach(([k, v], i) => {
    const row = document.createElement("div");
    const dt = document.createElement("dt");
    const dd = document.createElement("dd");
    dt.textContent = k;
    row.append(dt, dd);
    list.appendChild(row);
    typeInto(dd, v, 300 + i * 160, still);
  });
  if (!still) {
    const sweep = document.createElement("span");
    sweep.className = "readout-sweep";
    sweep.setAttribute("aria-hidden", "true");
    panel.appendChild(sweep);
  }
  panel.hidden = false;
};
