// Entry point. Vite bundles this into one hashed .js and one hashed .css, and
// the Go server resolves both names out of dist/.vite/manifest.json. Every page
// is a real document, so all this does is dispatch on <body data-page>.

import "@fontsource-variable/schibsted-grotesk";
import "@fontsource-variable/newsreader/opsz.css";
import "@fontsource-variable/newsreader/opsz-italic.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "@fontsource/ibm-plex-mono/latin-500.css";
import "@fontsource/ibm-plex-mono/latin-600.css";
import "@fontsource/libre-franklin/latin-800.css";
import "@fontsource/homemade-apple/latin-400.css";
import "./css/site.css";
import "./css/pages.css";

import { initMenu } from "./js/menu.js";
import { initReveal } from "./js/reveal.js";
import { initReadout } from "./js/readout.js";
import { initHome } from "./js/pages/home.js";
import { initCode } from "./js/pages/code.js";
import { initArt } from "./js/pages/art.js";
import { initContact } from "./js/pages/contact.js";

const PAGES = {
  index: initHome,
  code: initCode,
  art: initArt,
  contact: initContact,
};

// Each init is isolated, so one throwing can't leave the rest of the page dead.
const run = (name, fn) => {
  try {
    fn();
  } catch (err) {
    console.error(name + " failed", err);
  }
};

const start = () => {
  run("reveal", initReveal);
  run("menu", initMenu);
  run("readout", initReadout);
  const page = document.body.dataset.page;
  if (PAGES[page]) run(page, PAGES[page]);
};

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", start);
} else {
  start();
}
