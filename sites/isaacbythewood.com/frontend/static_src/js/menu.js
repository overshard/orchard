// The contents sheet. It drops over the page, Escape or the close button lifts
// it, and focus goes back to the button that opened it.

export const initMenu = () => {
  const menu = document.getElementById("menu");
  const open = document.querySelector(".tb-menu");
  if (!menu || !open) return;
  const close = menu.querySelector(".menu-close");
  const strip = menu.querySelector(".menu-strip");

  // The painting loads on first open, since the sheet is off screen until then.
  const fillStrip = () => {
    if (!strip || strip.dataset.filled) return;
    strip.dataset.filled = "true";
    strip.querySelectorAll("div").forEach((cell) => {
      const img = document.createElement("img");
      img.src = strip.dataset.src;
      img.alt = "";
      img.decoding = "async";
      cell.appendChild(img);
    });
  };

  const show = () => {
    fillStrip();
    menu.inert = false;
    menu.classList.add("is-open");
    open.setAttribute("aria-expanded", "true");
    document.documentElement.style.overflow = "hidden";
    close.focus({ preventScroll: true });
  };

  const hide = () => {
    menu.classList.remove("is-open");
    menu.inert = true;
    open.setAttribute("aria-expanded", "false");
    document.documentElement.style.overflow = "";
    open.focus({ preventScroll: true });
  };

  open.addEventListener("click", show);
  close.addEventListener("click", hide);
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && menu.classList.contains("is-open")) hide();
  });
  // A same page anchor leaves the sheet down over the place it scrolled to.
  menu.querySelectorAll("a[href*='#']").forEach((a) => {
    a.addEventListener("click", () => {
      if (a.pathname === location.pathname) hide();
    });
  });
};
