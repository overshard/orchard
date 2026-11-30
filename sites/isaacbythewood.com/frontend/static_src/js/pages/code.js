import { W, H, genome, cells, colours, draw } from "../frog.js";

const PX = 6;
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;

export function initCode() {
  initFrog();
  initCounts();
}

// pond's entry draws a frog off a fresh seed each visit, the same way pond
// deals one to every visitor, and a tap deals another.
function initFrog() {
  const cv = document.querySelector("[data-pond-frog]");
  if (!cv) return;
  const ctx = cv.getContext("2d");
  cv.width = W * PX;
  cv.height = H * PX;
  let g, hat, hop, last = 0, blinkAt = 0;

  function deal() {
    g = genome((Math.random() * 2 ** 32) >>> 0);
    const shape = Math.random() < 0.7 ? 1 + Math.floor(Math.random() * 15) : 0;
    hat = { shape, colour: 0 };
    hop = still ? 0 : 1;
  }

  function frame(ms) {
    const t = ms / 1000, dt = last ? t - last : 0;
    last = t;
    if (!blinkAt) blinkAt = t + 2 + Math.random() * 4;
    const blink = t > blinkAt;
    if (t > blinkAt + 0.14) blinkAt = t + 2 + Math.random() * 5;
    const lift = hop > 0 ? Math.sin(Math.PI * (1 - hop)) * 5 : 0;
    hop = Math.max(0, hop - dt * 1.6);
    const c = cells(g, "frog", { t: still ? 0 : t, hat: hat.shape, blink, breathe: still ? 0 : Math.sin(t * 2.2) * 0.35, legs: true });
    ctx.clearRect(0, 0, cv.width, cv.height);
    draw(ctx, c, W, H, colours(g, hat), 0, -Math.round(lift) * PX, PX);
    if (!still) requestAnimationFrame(frame);
  }

  deal();
  requestAnimationFrame(frame);
  cv.closest("button").addEventListener("click", () => {
    deal();
    if (still) requestAnimationFrame(frame);
  });
}

// The numbers count up once their row is on screen, and the server already
// rendered the final value so nothing depends on this running.
function initCounts() {
  if (still || !("IntersectionObserver" in window)) return;
  const fmt = new Intl.NumberFormat("en-US");
  const io = new IntersectionObserver((entries) => {
    entries.forEach((entry) => {
      if (!entry.isIntersecting) return;
      io.unobserve(entry.target);
      const el = entry.target;
      const end = Number(el.dataset.count);
      const t0 = performance.now();
      const tick = (now) => {
        const p = Math.min(1, (now - t0) / 900);
        el.textContent = fmt.format(Math.round(end * (1 - Math.pow(1 - p, 3))));
        if (p < 1) requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    });
  });
  document.querySelectorAll("[data-count]").forEach((el) => io.observe(el));
}
