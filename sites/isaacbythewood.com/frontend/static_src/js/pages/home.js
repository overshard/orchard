// The painting comes in as six strips once it has decoded, so the strips never
// slide in empty. A slow connection gets them after a second regardless.

export const initHome = () => {
  const plate = document.querySelector("[data-strips]");
  if (!plate) return;
  const img = plate.querySelector("img");
  let done = false;
  const go = () => {
    if (done) return;
    done = true;
    requestAnimationFrame(() => plate.classList.add("is-in"));
  };
  if (img.complete && img.naturalWidth > 0) go();
  else {
    img.addEventListener("load", go, { once: true });
    img.addEventListener("error", go, { once: true });
    if (img.decode) img.decode().then(go, go);
  }
  setTimeout(go, 1000);
};
