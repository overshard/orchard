// Fades each [data-rise] and stamps each [data-stamp] as it scrolls in. What
// is already on screen at load goes in a short cascade so it reads as one
// arrival instead of everything popping at once.

export const initReveal = () => {
  const items = [...document.querySelectorAll("[data-rise], [data-stamp]")];
  if (!items.length) return;

  if (!("IntersectionObserver" in window)) {
    items.forEach((el) => el.classList.add("is-in"));
    return;
  }

  let batch = 0;
  let frame = 0;
  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        const el = entry.target;
        el.style.setProperty("--d", Math.min(batch, 8) * 70 + "ms");
        batch++;
        el.classList.add("is-in");
        io.unobserve(el);
      });
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => (batch = 0));
    },
    { rootMargin: "0px 0px -8% 0px" },
  );
  items.forEach((el) => io.observe(el));
};
