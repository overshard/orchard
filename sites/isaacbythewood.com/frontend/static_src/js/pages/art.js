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
  });
};

const MAX_ZOOM = 8;

// A <dialog> opened with showModal, so the browser handles focus and Escape.
// The scan is drawn at a fit size and moved with one transform, and the larger
// file is only fetched once someone zooms past what the first one can show.
const initLightbox = () => {
  const box = document.querySelector(".lightbox");
  if (!box || typeof box.showModal !== "function") return;
  const img = box.querySelector(".lightbox-img");
  const loading = box.querySelector(".lightbox-loading");

  const revealed = () => {
    img.classList.add("is-in");
    loading.classList.add("is-gone");
  };
  img.addEventListener("load", revealed);
  img.addEventListener("error", revealed);

  document.querySelectorAll("[data-lightbox]").forEach((item) => {
    item.addEventListener("click", (e) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      img.classList.remove("is-in");
      loading.classList.remove("is-gone");
      img.alt = item.dataset.lightboxAlt || "";
      img.src = item.getAttribute("href");
      box.setAttribute("aria-label", item.dataset.lightboxAlt || "Artwork");
      box.showModal();
      if (img.complete && img.naturalWidth > 0) revealed();
    });
  });

  box.addEventListener("close", () => img.removeAttribute("src"));
  box.addEventListener("click", (e) => {
    if (e.target === box) box.close();
  });
  box.querySelector(".lightbox-close").addEventListener("click", () => box.close());
};

export const initArt = () => {
  initLightbox();
  initCanvases();
};
