// The telegraph on the contact page, a branching conversation written as
// cables. Every node a visitor reaches earns its stamp, and the last line of
// each cable is spelled out in Morse.

const MAIL = ["isaac@bythewood.me", "mailto:isaac@bythewood.me"];
const REPOS = ["repos.bythewood.me", "https://repos.bythewood.me/"];
const GH = ["also on GitHub", "https://github.com/overshard", true];

const TREE = {
  start: { s: "HELLO", k: "HI", m: ["Hey there!", "What brings you here?"], o: [["I want to work together", "collab", "WORK"], ["I have a job for you", "job", "JOB"], ["How does all this run?", "orchard", "HOW"], ["Just looking around", "browse", "LOOK"]] },
  collab: { s: "WORK", k: "WORK", m: ["Nice. I'm always up for side projects and open source.", "What did you have in mind?"], o: [["Something with AI agents", "agents", "AI"], ["A self hosted tool", "selfhost", "HOST"], ["Just give me your email", "email", "MAIL"]] },
  agents: { s: "AGENT", k: "AGENT", m: ["That's most of my day job lately, agent workflows and the testing around them.", "Email me the idea and how far along it is."], o: [["What's the day job?", "dayjob", "JOB"], ["Where do I send it?", "email", "WHERE"]] },
  selfhost: { s: "HOST", k: "HOST", m: ["My favorite kind. Everything on the Code page runs on one small server I own.", "If yours fits that shape I'd like to hear about it."], o: [["How does one server do all that?", "orchard", "HOW"], ["Where do I send it?", "email", "WHERE"]] },
  job: { s: "JOB", k: "JOB", m: ["I appreciate the interest.", "I'm a Senior Solutions Architect at Craftmaster Furniture and not actively looking.", "That said, if it's compelling, send it anyway."], o: [["What do you do there?", "dayjob", "WHAT"], ["Is there a resume?", "resume", "CV"], ["Where do I send it?", "email", "WHERE"]] },
  dayjob: { s: "CRAFT", k: "CRAFT", m: ["I focus on AI agent workflows, automated integration testing, and building systems for rapid releases without sacrificing stability or security.", "Two decades of experience across the full stack, from kernel modules to regulated healthcare environments."], o: [["Is there a resume?", "resume", "CV"], ["How do I reach you?", "email", "HOW"]] },
  resume: { s: "PAPER", k: "PDF", m: ["There's a PDF of it, set in Typst."], l: [["Open the resume", "/static/pdfs/resume-isaac-bythewood.pdf"]], o: [["How do I reach you?", "email", "HOW"], ["Something else", "start", "BACK"]] },
  orchard: { s: "ORCHARD", k: "ORCHARD", m: ["Everything I run lives in one monorepo called orchard, fifteen sites on one VPS.", "Mostly Go, very few outside dependencies, and all of it open source."], o: [["Can I see the code?", "source", "CODE"], ["Which one is your favorite?", "pond", "FAV"], ["Why one server?", "onebox", "WHY"]] },
  source: { s: "SOURCE", k: "SOURCE", m: ["It all lives on my own git server, with a browser on top.", "Every page on this site links to its own source too."], l: [REPOS, GH], o: [["Which one is your favorite?", "pond", "FAV"], ["Thanks!", "end", "TY"]] },
  onebox: { s: "ONE BOX", k: "VPS", m: ["It's cheap and I know where everything is.", "Four gigs of RAM keeps every site honest."], o: [["Can I see the code?", "source", "CODE"], ["Thanks!", "end", "TY"]] },
  pond: { s: "FROG", k: "FROG", m: ["Probably pond.", "Everybody who opens it gets a frog of their own. No account, just six words to keep it."], l: [["Get a frog", "https://pond.bythewood.me/"]], o: [["Something else", "start", "BACK"], ["Thanks!", "end", "TY"]] },
  browse: { s: "LOOK", k: "LOOK", m: ["Welcome! Feel free to look around.", "Want a pointer?"], o: [["The paintings", "art", "ART"], ["The servers", "orchard", "CODE"], ["I'm good", "end", "OK"]] },
  art: { s: "POUR", k: "POUR", m: ["Those are acrylic pours. I poured them and scanned them at full size.", "Click one on the Art page and it opens with nothing over it."], l: [["Go to the Art page", "/art"]], o: [["The servers?", "orchard", "CODE"], ["Thanks!", "end", "TY"]] },
  email: { s: "MAIL", k: "ISAAC@BYTHEWOOD.ME", m: ["Email is best.", "If it's interesting, I'll respond."], l: [MAIL, REPOS, ["LinkedIn", "https://www.linkedin.com/in/ibythewood/", true], GH], o: [["Thanks!", "end", "TY"]] },
  end: { s: "BYE", k: "BYE", m: ["Anytime! Take care."], o: [] },
};
const KEYS = Object.keys(TREE);

const MORSE = { A: ".-", B: "-...", C: "-.-.", D: "-..", E: ".", F: "..-.", G: "--.", H: "....", I: "..", J: ".---", K: "-.-", L: ".-..", M: "--", N: "-.", O: "---", P: ".--.", Q: "--.-", R: ".-.", S: "...", T: "-", U: "..-", V: "...-", W: ".--", X: "-..-", Y: "-.--", Z: "--..", 0: "-----", 1: ".----", 2: "..---", 3: "...--", 4: "....-", 5: ".....", 6: "-....", 7: "--...", 8: "---..", 9: "----.", "@": ".--.-.", ".": ".-.-.-", "/": "-..-." };

const el = (tag, cls, text) => {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text != null) n.textContent = text;
  return n;
};

const morse = (word, label) => {
  const wrap = el("div", "tg-morse");
  wrap.setAttribute("aria-label", word + " in Morse code");
  wrap.appendChild(el("span", "tg-label", word));
  const row = el("span", "tg-m");
  row.setAttribute("aria-hidden", "true");
  [...word].forEach((ch, i) => {
    if (i) row.appendChild(el("u"));
    [...(MORSE[ch] || "")].forEach((c) => row.appendChild(el(c === "." ? "i" : "b")));
  });
  wrap.appendChild(row);
  return wrap;
};

// Telegrams had no punctuation, so a full stop is a STOP and a comma is spelled.
const cableText = (text) => {
  const p = el("p", "tg-body");
  p.setAttribute("aria-label", text);
  text.toUpperCase().split(/(\s+)/).forEach((tok) => {
    if (!tok) return;
    if (/^\s+$/.test(tok)) return p.append(" ");
    const m = tok.match(/^(.*?)([.!?,]+)$/);
    if (m && !tok.includes("@")) {
      if (m[1]) p.append(el("span", null, m[1]));
      const comma = m[2].includes(",");
      const mark = el("span", comma ? "tg-comma" : "tg-stop", comma ? "COMMA" : "STOP");
      mark.setAttribute("aria-hidden", "true");
      p.append(mark);
    } else p.append(el("span", null, tok));
  });
  [...p.children].forEach((c) => c.setAttribute("aria-hidden", "true"));
  return p;
};

// One Morse unit in ms. Real keying at 20 words a minute would take about a
// minute a cable, so this runs far faster and keeps the rhythm.
const UNIT = 6;

const tokens = (text) => {
  const out = [];
  text.toUpperCase().split(/(\s+)/).forEach((tok) => {
    if (!tok) return;
    if (/^\s+$/.test(tok)) return out.push({ space: true });
    const m = tok.match(/^(.*?)([.!?,]+)$/);
    const word = m && !tok.includes("@") ? m[1] : tok;
    [...word].forEach((ch) => out.push({ ch }));
    if (m && !tok.includes("@")) out.push({ mark: m[2].includes(",") ? "COMMA" : "STOP" });
  });
  return out;
};

// A sentence as the strip of tape a clerk would cut off and glue to the form.
const strip = (text) => {
  const s = el("p", "tg-strip");
  s.setAttribute("aria-hidden", "true");
  tokens(text).forEach((t) => {
    if (t.space) s.append(" ");
    else if (t.ch) s.append(t.ch);
    else s.append(el("span", t.mark === "COMMA" ? "tg-comma" : "tg-stop", t.mark));
  });
  return s;
};

export const initContact = () => {
  const root = document.querySelector("[data-telegraph]");
  if (!root) return;

  const seen = new Set(["start"]);
  let at = "start";
  let lastRef = "";
  let count = 0;

  const bar = el("div", "tg-bar");
  bar.append(el("span", null, "TELEGRAPH OFFICE · ELKIN, N.C. · STATION IB"));
  const tally = el("span");
  bar.append(tally);
  const stampLabel = el("div", "tg-label", "STAMPS RECEIVED");
  stampLabel.style.padding = "12px 16px 0";
  const stamps = el("div", "tg-stamps");
  stamps.setAttribute("aria-label", "Stamps collected");
  const log = el("div", "tg-log");
  log.setAttribute("aria-live", "polite");
  const keys = el("div", "tg-keys");
  root.append(bar, stampLabel, stamps, log, keys);

  const drawStamps = (fresh) => {
    stamps.replaceChildren();
    KEYS.forEach((k, i) => {
      const got = seen.has(k);
      const s = el("div", "tg-stamp" + (got ? " got" : "") + (k === fresh ? " new" : ""));
      const inner = el("span", null, got ? TREE[k].s : "?");
      inner.append(el("small", null, "004." + (i + 1)));
      s.append(inner);
      stamps.append(s);
    });
    tally.textContent = seen.size + " OF " + KEYS.length + " STAMPS";
  };

  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  let rushing = false;
  let run = 0;
  let current = Promise.resolve();
  const wait = (ms) => (rushing ? Promise.resolve() : new Promise((r) => setTimeout(r, ms)));

  // Keys one character and hands each dot or dash to onSym as it sounds.
  const keyChar = async (ch, onSym) => {
    for (const c of MORSE[ch] || "") {
      if (rushing) return;
      onSym(c);
      await wait(c === "." ? UNIT * 2 : UNIT * 4);
    }
    await wait(UNIT * 2);
  };

  // Keeps a node's bottom edge in view, measured against the log itself since
  // offsetTop depends on which ancestor is positioned.
  const follow = (node) => {
    const gap = node.getBoundingClientRect().bottom - log.getBoundingClientRect().bottom + 16;
    if (gap > 0) log.scrollTo({ top: log.scrollTop + gap, behavior: still ? "auto" : "smooth" });
  };

  // The tape prints along the bottom of the slip as the cable comes in, and
  // each finished sentence is cut off and pasted above it.
  const receive = async (slip, lines, my) => {
    const feed = el("div", "tg-feed");
    feed.setAttribute("aria-hidden", "true");
    const reel = el("div", "tg-reel");
    feed.append(reel);
    const pasted = el("div", "tg-pasted");
    slip.append(pasted, feed);
    follow(feed);
    for (const line of lines) {
      const tape = el("span", "tg-tape");
      reel.replaceChildren(tape);
      for (const t of tokens(line)) {
        if (rushing || my !== run) break;
        if (t.space) {
          tape.append(el("span", "tg-cell sp"));
          await wait(UNIT * 4);
          continue;
        }
        for (const ch of t.ch || t.mark) {
          const cell = el("span", "tg-cell");
          const marks = el("span", "tg-m");
          const letter = el("span");
          cell.append(marks, letter);
          tape.append(cell);
          await keyChar(ch, (c) => marks.append(el(c === "." ? "i" : "b")));
          letter.textContent = ch;
        }
      }
      if (my !== run) return false;
      pasted.append(strip(line));
      follow(feed);
      await wait(UNIT * 20);
    }
    feed.remove();
    return my === run;
  };

  const cable = async (key) => {
    const n = TREE[key];
    count++;
    lastRef = "004." + String(KEYS.indexOf(key) + 1).padStart(2, "0") + "." + String(count).padStart(2, "0");
    const slip = el("div", "tg-slip");
    slip.append(el("span", "tg-cls", "UNCLASSIFIED"));
    const grid = el("div", "tg-grid");
    const ck = n.m.join(" ").split(/\s+/).filter(Boolean).length;
    [["FM", "ISAAC BYTHEWOOD, ELKIN N.C."], ["NO", lastRef], ["TO", "YOU"], ["CK", ck + " WORDS"]].forEach(([k, v]) => {
      const s = el("span");
      s.append(el("b", null, k), v);
      grid.append(s);
    });
    slip.append(grid);
    slip.setAttribute("aria-label", n.m.join(" "));
    log.append(slip);
    if (still) n.m.forEach((t) => slip.append(cableText(t)));
    else if (!(await receive(slip, n.m, run))) return;
    slip.append(morse(n.k));
    if (n.l) {
      const links = el("div", "tg-links");
      n.l.forEach(([label, href, small]) => {
        const a = el("a", "tg-link" + (small ? " small" : ""), label);
        a.href = href;
        if (/^https?:/.test(href)) {
          a.target = "_blank";
          a.rel = "noopener";
        }
        links.append(a);
      });
      slip.append(links);
    }
    follow(slip);
  };

  const reply = async (label, code) => {
    const box = el("div", "tg-you");
    box.append(el("span", "tg-label", "REPLY TO " + lastRef), el("p", null, "YOU · " + label.toUpperCase()));
    const sent = morse(code);
    box.append(sent);
    log.append(box);
    follow(box);
    if (still) return;
    const row = sent.querySelector(".tg-m");
    row.replaceChildren();
    for (const [i, ch] of [...code].entries()) {
      if (i) row.append(el("u"));
      await keyChar(ch, (c) => row.append(el(c === "." ? "i" : "b")));
    }
  };

  const drawKeys = () => {
    keys.replaceChildren(el("span", "tg-label", "SELECT A REPLY"));
    const opts = TREE[at].o;
    opts.forEach(([label, next, code], i) => {
      const b = el("button", "tg-key");
      b.type = "button";
      b.append(el("b", null, String(i + 1)), label);
      b.addEventListener("click", () => go(label, next, code));
      keys.append(b);
    });
    if (!opts.length) {
      const left = KEYS.length - seen.size;
      const b = el("button", "tg-key");
      b.type = "button";
      b.append(el("b", null, "↺"), left > 0 ? "Send another, " + left + " stamps left" : "Every stamp found. Send another anyway");
      b.addEventListener("click", () => {
        run++;
        at = "start";
        log.replaceChildren();
        log.scrollTop = 0;
        count = 0;
        current = cable("start");
        drawStamps();
        drawKeys();
      });
      keys.append(b);
    }
  };

  // A reply sent while a cable is still coming in finishes that cable first.
  const go = async (label, next, code) => {
    rushing = true;
    await current;
    rushing = false;
    at = next;
    const fresh = seen.has(next) ? null : next;
    seen.add(next);
    drawStamps(fresh);
    drawKeys();
    const first = keys.querySelector("button");
    if (first) first.focus({ preventScroll: true });
    const my = run;
    current = reply(label, code).then(() => (my === run ? cable(next) : null));
  };

  drawStamps();
  drawKeys();
  // The first cable waits until the office is on screen.
  if ("IntersectionObserver" in window && !still) {
    const io = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting)) return;
      io.disconnect();
      current = cable("start");
    });
    io.observe(root);
  } else current = cable("start");
};
