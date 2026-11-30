// The art page: a lightbox over the pours, and three generative canvases that
// play one at a time.

import { constellations } from "../canvas/constellations.js";
import { retrostars } from "../canvas/retrostars.js";
import { slimemold } from "../canvas/slimemold.js";

const FACTORIES = {
  constellations: (cvs) => constellations(cvs, { numStars: 50 }),
  retrostars: (cvs) => retrostars(cvs, { numStars: 50 }),
  slimemold: (cvs) => slimemold(cvs, {}),
};

const initCanvases = () => {
  const running = new Map();
  let active = null;

  // Built on first play, since slime mold alone allocates two Float32Arrays
  // over the whole grid plus thousands of agents.
  const instanceFor = (name, cvs) => {
    if (!running.has(name)) running.set(name, FACTORIES[name](cvs));
    return running.get(name);
  };

  const label = (button, on) => {
    button.dataset.active = on ? "true" : "false";
    button.textContent = on ? "PAUSE" : "PLAY";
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
      active = null;
      label(button, false);
    };

    button.addEventListener("click", () => (button.dataset.active === "true" ? pause() : play()));

    // Autoplay waits until the canvas is on screen, so it costs nothing above
    // the fold.
    if (button.dataset.autoplay === "true" && "IntersectionObserver" in window) {
      const io = new IntersectionObserver((entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          io.disconnect();
          if (!active) play();
        }
      });
      io.observe(cvs);
    }
  });
};

// A <dialog> opened with showModal, so the browser handles focus and Escape.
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
