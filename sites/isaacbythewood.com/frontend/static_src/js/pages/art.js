// The art page: a lightbox to explore each pour's scan, and three generative
// canvases where one runs at a time and the others hold a still frame.

import { constellations } from "../canvas/constellations.js";
import { retrostars } from "../canvas/retrostars.js";
import { slimemold } from "../canvas/slimemold.js";

const FACTORIES = {
  constellations: (cvs) => constellations(cvs, { numStars: 50 }),
  retrostars: (cvs) => retrostars(cvs, { numStars: 50 }),
  slimemold: (cvs) => slimemold(cvs, {}),
};

// How long a canvas runs before it's stopped for its still, since slime mold
// starts blank and needs a few seconds of trails to look like anything.
const WARMUP = { constellations: 300, retrostars: 300, slimemold: 2500 };

const initCanvases = () => {
  const running = new Map();
  let active = null;
  let queue = Promise.resolve();

  const instanceFor = (name, cvs) => {
    if (!running.has(name)) running.set(name, FACTORIES[name](cvs));
    return running.get(name);
  };

  const label = (button, on) => {
    button.dataset.active = on ? "true" : "false";
    button.querySelector("span").textContent = on ? "RUNNING" : "STILL";
  };

  document.querySelectorAll("[data-art-toggle]").forEach((button) => {
    const name = button.dataset.artToggle;
    const cvs = document.querySelector(`[data-art-canvas="${name}"]`);
    if (!cvs || !FACTORIES[name]) return;

    const play = () => {
      if (active && active !== name) {
        running.get(active)?.stop();
        label(document.querySelector(`[data-art-toggle="${active}"]`), false);
      }
      active = name;
      instanceFor(name, cvs).start();
      label(button, true);
    };
    const pause = () => {
      running.get(name)?.stop();
      if (active === name) active = null;
      label(button, false);
    };
    // Stills are made one at a time so two warmups never run together.
    const still = () => {
      queue = queue.then(
        () =>
          new Promise((done) => {
            if (active === name) return done();
            const inst = instanceFor(name, cvs);
            inst.start();
            setTimeout(() => {
              if (active !== name) inst.stop();
              done();
            }, WARMUP[name]);
          }),
      );
    };

    button.addEventListener("click", () => (button.dataset.active === "true" ? pause() : play()));

    // Nothing is built until a canvas is on screen.
    if (!("IntersectionObserver" in window)) return;
    const io = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting)) return;
      io.disconnect();
      if (button.dataset.autoplay === "true" && !active) play();
      else still();
    });
    io.observe(cvs);

    // A resize wipes a canvas, so one that's holding a still makes a new one.
    let wait = 0;
    let size = "";
    window.addEventListener("resize", () => {
      const now = cvs.offsetWidth + "x" + cvs.offsetHeight;
      if (!running.has(name) || active === name || now === size) return;
      size = now;
      clearTimeout(wait);
      wait = setTimeout(still, 300);
    });
  });
};

// Zoom stops a little past where the large file is drawn pixel for pixel.
const ZOOM_WIDTH = 3200;

// A <dialog> opened with showModal, so the browser handles focus and Escape.
// The scan is drawn at a fit size and moved with one transform, and the larger
// file is only fetched once someone zooms past what the first one can show.
const initLightbox = () => {
  const box = document.querySelector(".lightbox");
  if (!box || typeof box.showModal !== "function") return;
  const items = [...document.querySelectorAll("[data-lightbox]")];
  const view = box.querySelector(".lb-view");
  const img = box.querySelector(".lb-img");
  const loading = box.querySelector(".lb-loading");
  const mini = box.querySelector(".lb-mini");
  const miniImg = mini.querySelector("img");
  const miniBox = mini.querySelector("i");
  const zoomLabel = box.querySelector(".lb-zoom");
  const prev = box.querySelector(".lb-prev");
  const next = box.querySelector(".lb-next");

  let at = 0;
  let ratio = 1.3;
  let base = { w: 0, h: 0 };
  let s = 1;
  let tx = 0;
  let ty = 0;
  let zoomed = false;

  const fit = () => {
    const W = view.clientWidth;
    const H = view.clientHeight;
    const w = Math.min(W, H * ratio);
    base = { w, h: w / ratio };
    img.style.width = base.w + "px";
    img.style.height = base.h + "px";
  };

  const clamp = () => {
    const W = view.clientWidth;
    const H = view.clientHeight;
    const w = base.w * s;
    const h = base.h * s;
    tx = w <= W ? (W - w) / 2 : Math.min(0, Math.max(W - w, tx));
    ty = h <= H ? (H - h) / 2 : Math.min(0, Math.max(H - h, ty));
  };

  const draw = () => {
    clamp();
    img.style.transform = `translate(${tx}px, ${ty}px) scale(${s})`;
    const w = base.w * s;
    const h = base.h * s;
    const fx = Math.max(0, -tx / w);
    const fy = Math.max(0, -ty / h);
    miniBox.style.left = fx * 100 + "%";
    miniBox.style.top = fy * 100 + "%";
    miniBox.style.width = Math.min(1, view.clientWidth / w) * 100 + "%";
    miniBox.style.height = Math.min(1, view.clientHeight / h) * 100 + "%";
    view.classList.toggle("is-zoomed", s > 1.01);
    zoomLabel.textContent = (Math.round(s * 10) / 10).toString().replace(/\.0$/, "") + "×";
    if (s > 1.5 && !zoomed) {
      zoomed = true;
      const big = new Image();
      big.src = items[at].dataset.zoom;
      const want = at;
      big.decode().then(
        () => {
          if (want === at) img.src = big.src;
        },
        () => {},
      );
    }
  };

  const zoomAt = (px, py, to) => {
    const most = Math.max(2, (ZOOM_WIDTH / (base.w * (window.devicePixelRatio || 1))) * 1.25);
    const ns = Math.min(most, Math.max(1, to));
    tx = px - (px - tx) * (ns / s);
    ty = py - (py - ty) * (ns / s);
    s = ns;
    draw();
  };

  const show = (i) => {
    at = (i + items.length) % items.length;
    const item = items[at];
    const [w, h] = (item.dataset.scan || "").split("x").map(Number);
    ratio = w && h ? w / h : 1.3;
    s = 1;
    zoomed = false;
    img.classList.remove("is-in");
    loading.classList.remove("is-gone");
    img.alt = item.dataset.lightboxAlt || "";
    img.src = item.getAttribute("href");
    miniImg.src = item.getAttribute("href");
    box.setAttribute("aria-label", item.dataset.lightboxAlt || "Artwork");
    box.querySelector(".lb-num").textContent = `PLATE ${item.dataset.plate} OF ${items[0].dataset.plate}`;
    box.querySelector(".lb-title").textContent = item.dataset.title || "";
    box.querySelector(".lb-scan").textContent = w ? `SCAN ${w} × ${h}` : "";
    const key = box.querySelector(".lb-key");
    key.replaceChildren(
      ...(item.dataset.key ? item.dataset.key.split(",") : []).map((hex) => {
        const sw = document.createElement("span");
        sw.className = "sw";
        const chip = document.createElement("i");
        chip.style.background = hex;
        const name = document.createElement("span");
        name.textContent = hex;
        sw.append(chip, name);
        return sw;
      }),
    );
    const p = items[(at - 1 + items.length) % items.length];
    const n = items[(at + 1) % items.length];
    prev.querySelector("span").textContent = p.dataset.plate;
    next.querySelector("span").textContent = n.dataset.plate;
    prev.setAttribute("aria-label", "Previous, plate " + p.dataset.plate);
    next.setAttribute("aria-label", "Next, plate " + n.dataset.plate);
    fit();
    draw();
    if (img.complete && img.naturalWidth > 0) revealed();
  };

  const revealed = () => {
    img.classList.add("is-in");
    loading.classList.add("is-gone");
  };
  img.addEventListener("load", revealed);
  img.addEventListener("error", revealed);

  items.forEach((item, i) => {
    item.addEventListener("click", (e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      box.showModal();
      show(i);
    });
  });

  prev.addEventListener("click", () => show(at - 1));
  next.addEventListener("click", () => show(at + 1));
  box.querySelector(".lb-close").addEventListener("click", () => box.close());
  box.addEventListener("click", (e) => {
    if (e.target === box) box.close();
  });
  box.addEventListener("close", () => {
    img.removeAttribute("src");
    miniImg.removeAttribute("src");
  });
  box.addEventListener("keydown", (e) => {
    const r = view.getBoundingClientRect();
    if (e.key === "ArrowRight") show(at + 1);
    else if (e.key === "ArrowLeft") show(at - 1);
    else if (e.key === "+" || e.key === "=") zoomAt(r.width / 2, r.height / 2, s * 1.5);
    else if (e.key === "-") zoomAt(r.width / 2, r.height / 2, s / 1.5);
    else if (e.key === "0") zoomAt(r.width / 2, r.height / 2, 1);
    else return;
    e.preventDefault();
  });
  window.addEventListener("resize", () => {
    if (!box.open) return;
    fit();
    draw();
  });

  view.addEventListener(
    "wheel",
    (e) => {
      e.preventDefault();
      const r = view.getBoundingClientRect();
      zoomAt(e.clientX - r.left, e.clientY - r.top, s * Math.exp(-e.deltaY * 0.0015));
    },
    { passive: false },
  );
  view.addEventListener("dblclick", (e) => {
    const r = view.getBoundingClientRect();
    zoomAt(e.clientX - r.left, e.clientY - r.top, s > 1.01 ? 1 : 3);
  });

  // One pointer drags, two pinch. Pointer events cover mouse, pen and touch.
  const pointers = new Map();
  let pinch = null;
  view.addEventListener("pointerdown", (e) => {
    view.setPointerCapture(e.pointerId);
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    view.classList.add("is-dragging");
    if (pointers.size === 2) {
      const [a, b] = [...pointers.values()];
      pinch = { d: Math.hypot(a.x - b.x, a.y - b.y), s };
    }
  });
  view.addEventListener("pointermove", (e) => {
    const last = pointers.get(e.pointerId);
    if (!last) return;
    const now = { x: e.clientX, y: e.clientY };
    pointers.set(e.pointerId, now);
    if (pointers.size === 2 && pinch) {
      const [a, b] = [...pointers.values()];
      const r = view.getBoundingClientRect();
      zoomAt((a.x + b.x) / 2 - r.left, (a.y + b.y) / 2 - r.top, pinch.s * (Math.hypot(a.x - b.x, a.y - b.y) / pinch.d));
    } else if (pointers.size === 1) {
      tx += now.x - last.x;
      ty += now.y - last.y;
      draw();
    }
  });
  const lift = (e) => {
    pointers.delete(e.pointerId);
    if (pointers.size < 2) pinch = null;
    if (!pointers.size) view.classList.remove("is-dragging");
  };
  view.addEventListener("pointerup", lift);
  view.addEventListener("pointercancel", lift);
};

export const initArt = () => {
  initLightbox();
  initCanvases();
};
