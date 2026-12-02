// cron's own page behaviour. Everything works without it, the forms all post
// and the quick add box shows what it read on a page of its own instead.
const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

// The suite's toast lives in a module under a hashed name, so ask for one.
const toast = (text, opts = {}) => document.dispatchEvent(new CustomEvent("o-toast", { detail: { text, ...opts } }));

const node = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};

const post = async (url, form) => {
  const res = await fetch(url, { method: "POST", credentials: "same-origin", body: form ? new URLSearchParams(form) : undefined });
  const body = await res.json().catch(() => ({ error: "the answer didn't parse" }));
  if (!res.ok) throw new Error(body.error || `http ${res.status}`);
  return body;
};

// ------------------------------------------------------------ the job form

const form = document.querySelector("form.job");

if (form) {
  const when = form.elements.when;
  const out = $("[data-when-out]", form);
  const cal = $("[data-when-cal]", form);
  const adv = $("details.adv", form);
  const pick = () => form.querySelector('input[name="schedule"]:checked')?.value || "once";
  let timer;
  let asked = 0;

  const showFields = () => {
    for (const el of form.querySelectorAll("[data-for]")) el.hidden = el.dataset.for !== pick();
  };

  const draw = (p) => {
    out.replaceChildren();
    const head = node("div");
    head.append(node("span", "o-lab plain o-muted", p.kind === "once" ? "once" : "cron"));
    head.append(node("div", "cronout", p.kind === "once" ? p.at.replace("T", " ") : p.cron));
    head.append(node("div", "say", p.say));
    const next = node("div");
    next.append(node("span", "o-lab plain o-muted", `next ${p.next.length}`));
    for (const n of p.next) {
      const ev = node("div", "o-ev");
      ev.append(node("span", "t", n.text.replace(/ \d+:\d+[ap]m$/, "")));
      ev.append(node("span", "x o-mono", `${n.text.match(/\d+:\d+[ap]m$/)?.[0] || ""} · ${n.in}`));
      next.append(ev);
    }
    out.append(head, next);
    cal.replaceChildren();
    p.days.forEach((d, i) => {
      const c = node("div", i === 0 ? "today" : "");
      c.dataset.tip = `${d.day} · ${d.fires} ${d.fires === 1 ? "fire" : "fires"}`;
      c.append(node("b", "", d.day));
      if (d.fires > 6) c.append(node("span", "o-brass", `×${d.fires}`));
      else for (let k = 0; k < d.fires; k++) c.append(node("i", "dot"));
      cal.append(c);
    });
  };

  const refuse = (msg) => {
    out.replaceChildren();
    const n = node("div", "o-note bad");
    n.append(node("span", "o-lab o-bad", "not a schedule"), msg);
    out.append(n);
    cal.replaceChildren();
  };

  // A later answer can't be overwritten by an earlier one that came back slow.
  const preview = async (q, fill) => {
    const mine = ++asked;
    try {
      const res = await fetch("/api/preview?" + new URLSearchParams(q), { credentials: "same-origin" });
      const body = await res.json();
      if (mine !== asked) return;
      if (!res.ok) return refuse(body.error);
      draw(body);
      if (fill) {
        form.querySelector(`input[name="schedule"][value="${body.kind === "once" ? "once" : "repeat"}"]`).checked = true;
        if (body.kind === "once") form.elements.at.value = body.at;
        else form.elements.cron.value = body.cron;
        showFields();
      }
    } catch {
      if (mine === asked) out.replaceChildren();
    }
  };

  const fromAdvanced = () => {
    const mode = pick();
    const v = form.elements[mode === "repeat" ? "cron" : "at"].value.trim();
    if (!v) {
      out.replaceChildren();
      cal.replaceChildren();
      return;
    }
    preview({ [mode === "repeat" ? "cron" : "at"]: v }, false);
  };

  const update = () => (when.value.trim() ? preview({ when: when.value }, true) : fromAdvanced());

  when.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(update, 200);
  });
  adv.addEventListener("input", () => {
    // Typing in the exact fields means they're what counts.
    when.value = "";
    clearTimeout(timer);
    timer = setTimeout(fromAdvanced, 250);
  });
  adv.addEventListener("change", (e) => {
    if (e.target.name !== "schedule") return;
    showFields();
    when.value = "";
    fromAdvanced();
  });

  const ex = $("[data-examples]", form);
  ex.hidden = false;
  ex.addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    when.value = b.textContent;
    when.focus();
    update();
  });

  showFields();
  update();

  // The kind decides what the message box is for, so its label and the hint
  // under the kind follow the choice.
  const hint = form.querySelector("[data-kind-hint]");
  const label = form.elements.message?.closest("label")?.querySelector("span");
  const words = {
    notify: ["Sends the message as written.", "Message"],
    prompt: ["The model looks it up with web search and only pushes when the answer is worth it.", "What to look up"],
    quote: ["Pushes the first trade of the ticker, then the change at most every five minutes.", "Ticker"],
  };
  form.addEventListener("change", (e) => {
    if (e.target.name !== "kind" || !words[e.target.value]) return;
    [hint.textContent, label.textContent] = words[e.target.value];
  });
}

// ------------------------------------------------------------ try it

const tryBtn = $("[data-try]");

if (tryBtn) {
  const st = $("[data-try-st]");
  const bar = $("[data-try-bar]");
  const kv = $("[data-try-kv]");
  const push = $("[data-try-push]");
  const clk = $("[data-try-clk]");
  const name = $("h1")?.textContent.trim() || "cron";
  let busy = false;

  const pushCard = (dim, title, body, right) => {
    const p = node("div", dim ? "o-push dim" : "o-push");
    const h = node("div", "h");
    h.append(node("span", "", `ntfy · cron · ${name.toLowerCase()}`), node("span", "", right));
    p.append(h, node("b", "", title), body);
    if (!dim) {
      const acts = node("div", "acts");
      acts.append(node("span", "", "Open"), node("span", "", "Snooze 1h"));
      p.append(acts);
    }
    return p;
  };

  const row = (k, v) => {
    kv.append(node("dt", "", k), node("dd", "", v));
  };

  const run = async () => {
    if (busy) return;
    busy = true;
    tryBtn.disabled = true;
    st.textContent = "trying, nothing is sent";
    bar.className = "";
    void bar.offsetWidth;
    bar.classList.add("go");
    try {
      const t = await post(`/jobs/${tryBtn.dataset.try}/try`);
      clk.textContent = new Intl.DateTimeFormat("en-US", { timeZone: "America/New_York", hour: "numeric", minute: "2-digit" }).format(new Date()).replace(/\s?([AP]M)$/, (_, ap) => ap.toLowerCase());
      kv.replaceChildren();
      kv.hidden = false;
      row("took", t.ms < 1000 ? `${t.ms}ms` : `${(t.ms / 1000).toFixed(1)}s`);
      if (t.err) {
        st.textContent = "it failed · not sent";
        st.className = "o-mono o-bad small";
        row("error", t.err);
        push.replaceChildren(pushCard(true, "It would fail", t.err, "–"));
      } else if (t.push) {
        st.textContent = "would push · not sent";
        st.className = "o-mono o-brass small";
        row("title", t.title);
        push.replaceChildren(pushCard(false, t.title, t.body, "now"));
      } else {
        st.textContent = "would stay quiet · not sent";
        st.className = "o-mono o-muted small";
        row("found", t.body || "nothing worth a push");
        push.replaceChildren(pushCard(true, "No push", t.body || "Nothing worth a push this time.", "–"));
      }
      row("sent", "No, this was a try. Run now sends for real.");
    } catch (err) {
      st.textContent = err.message;
      st.className = "o-mono o-bad small";
    } finally {
      busy = false;
      tryBtn.disabled = false;
      bar.classList.remove("go");
      bar.classList.add("done");
    }
  };

  tryBtn.addEventListener("click", run);
  if (location.hash === "#try") {
    $("#try")?.scrollIntoView({ block: "start" });
    run();
  }
}

// ------------------------------------------------------------ the jobs table

// The bulk form has one undo line, so it's written for the button pressed.
const bulk = $("#bulk");
if (bulk) {
  bulk.addEventListener("click", (e) => {
    const b = e.target.closest('button[name="do"]');
    if (!b) return;
    const n = bulk.querySelectorAll("input[data-bulk-id]").length;
    bulk.dataset.undo = `${b.value === "pause" ? "Pausing" : "Resuming"} ${n} ${n === 1 ? "job" : "jobs"}`;
  });
}

for (const f of document.querySelectorAll("form[data-autosubmit]")) {
  f.addEventListener("change", () => f.requestSubmit());
}

for (const f of document.querySelectorAll("form[data-confirm]")) {
  f.addEventListener("submit", (e) => {
    if (!confirm(f.dataset.confirm)) e.preventDefault();
  });
}

// ------------------------------------------------------------ the calendar

// The month, the filters and the picked day swap in place from the page the
// server would have sent, so a tap keeps the scroll. Any failure falls back to
// a normal load.
const band = $(".calband");
const phone = matchMedia("(max-width: 700px)");
let swap = null;

// The filter row scrolls sideways on a phone, so its edge fades while there's more.
const fadeFilters = () => {
  const f = $(".flt");
  if (f) f.classList.toggle("more", f.scrollLeft + f.clientWidth < f.scrollWidth - 2);
};
document.addEventListener("scroll", (e) => e.target instanceof Element && e.target.matches(".flt") && fadeFilters(), true);
addEventListener("resize", fadeFilters);
fadeFilters();

const shutChanges = () => {
  if (phone.matches) for (const d of $$("details.chg")) d.open = false;
};

if (band) {
  const parts = [".o-ph", ".flt", ".calband"];
  const held = new Set();
  let ctl;

  const fallback = (url, f) => {
    if (f) HTMLFormElement.prototype.submit.call(f);
    else location.assign(url);
  };

  // fail replaces the fallback, for a post that mustn't be sent twice.
  swap = async (url, { form, body, how = "push", toDay = false, fail } = {}) => {
    ctl?.abort();
    ctl = new AbortController();
    const opts = { credentials: "same-origin", signal: ctl.signal };
    if (form || body) {
      opts.method = "POST";
      opts.body = new URLSearchParams(body || new FormData(form));
    }
    let doc, res;
    try {
      res = await fetch(url, opts);
      if (!res.ok || !(res.headers.get("content-type") || "").includes("text/html")) throw new Error(`http ${res.status}`);
      doc = new DOMParser().parseFromString(await res.text(), "text/html");
      if (!$(".calband", doc)) throw new Error("not the calendar");
    } catch (err) {
      if (err.name === "AbortError") return false;
      if (fail) fail();
      else fallback(url, form);
      return false;
    }
    const wasOpen = $("details.chg")?.open;
    const doneOpen = $("details.tdone")?.open;
    // A form still waiting out its undo toast has to stay in the page to be sent.
    for (const f of held) {
      if (!f.isConnected || f.dataset.held) continue;
      f.hidden = true;
      f.dataset.held = "1";
      document.body.append(f);
    }
    for (const sel of parts) {
      const now = $(sel);
      const next = $(sel, doc);
      if (now && next) now.replaceWith(next);
    }
    const back = $("form[data-quick] input[name=back]");
    const nb = $("form[data-quick] input[name=back]", doc);
    if (back && nb) back.value = nb.value;
    document.title = doc.title;
    if (!wasOpen) shutChanges();
    if (doneOpen && $("details.tdone")) $("details.tdone").open = true;
    for (const n of $$("[data-toast]", doc)) toast(n.dataset.toast, { kind: n.dataset.kind || "" });
    if (how === "push") history.pushState({ cal: 1 }, "", res.url);
    else if (how === "replace") history.replaceState({ cal: 1 }, "", res.url);
    if (toDay) $("#day")?.scrollIntoView({ block: "nearest" });
    fadeFilters();
    return true;
  };

  shutChanges();
  history.replaceState({ cal: 1 }, "");
  addEventListener("popstate", (e) => {
    if (e.state?.cal) swap(location.href, { how: "none" });
  });

  document.addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = e.target.closest("a[href]");
    if (!a || !a.closest(parts.join(", ")) || a.target) return;
    const u = new URL(a.href, location.href);
    if (u.origin !== location.origin || u.pathname !== "/") return;
    e.preventDefault();
    swap(u.href, { toDay: a.matches(".mc, .odc") });
  });

  // The suite holds back a data-undo form until its toast runs out, then
  // submits it again, and that second submit is the one sent from here.
  document.addEventListener("submit", (e) => {
    const f = e.target;
    if (!(f instanceof HTMLFormElement) || f.method !== "post" || !(f.closest(".calband") || f.dataset.held)) return;
    if (f.dataset.undo && !f.dataset.undoGo) {
      held.add(f);
      return;
    }
    if (e.defaultPrevented) return;
    e.preventDefault();
    held.delete(f);
    const ck = f.matches(".ckf") ? $(".ck", f) : null;
    if (!ck) {
      swap(f.action, { form: f, how: "replace" }).then(() => f.dataset.held && f.remove());
      return;
    }
    ck.classList.toggle("on");
    const title = ck.getAttribute("aria-label").replace(/^[^:]*: /, "");
    swap(f.action, { form: f, how: "replace" }).then((ok) => {
      if (!ok) return;
      // The newest change right after this swap is this tick, and the undo
      // must stay on it whatever lands in the list after.
      const mine = $("details.chg form[action^='/changes/']")?.getAttribute("action");
      toast(`${ck.classList.contains("on") ? "Ticked" : "Unticked"} ${title}`, {
        ms: 5000,
        undo: () => {
          if (!mine) return;
          const u = document.createElement("form");
          u.method = "post";
          u.action = mine;
          u.hidden = true;
          const b = $("form[data-quick] input[name=back]");
          if (b) u.append(Object.assign(document.createElement("input"), { type: "hidden", name: "back", value: b.value }));
          document.body.append(u);
          swap(mine, { form: u, how: "replace" }).then(() => u.remove());
        },
      });
    });
  });

  let x0 = null;
  let y0 = 0;
  document.addEventListener(
    "touchstart",
    (e) => {
      x0 = null;
      if (!e.target.closest(".mo2") || e.touches.length !== 1) return;
      x0 = e.touches[0].clientX;
      y0 = e.touches[0].clientY;
    },
    { passive: true },
  );
  document.addEventListener("touchend", (e) => {
    if (x0 == null) return;
    const dx = e.changedTouches[0].clientX - x0;
    const dy = e.changedTouches[0].clientY - y0;
    x0 = null;
    if (Math.abs(dx) <= 60 || Math.abs(dy) >= 40) return;
    const a = $(`a[data-nav="${dx < 0 ? "next" : "prev"}"]`);
    if (a) swap(a.href);
  });
}

// ------------------------------------------------------------ quick add

const quick = $("form[data-quick]");

if (quick) {
  const box = quick.elements.q;
  const add = quick.querySelector('button[type="submit"]');
  const out = $("[data-quick-out]");
  const ex = $("[data-quick-ex]");
  quick.elements.confirm.value = "1";
  add.disabled = true;
  ex.hidden = false;
  let timer;
  let asked = 0;

  const field = (label, text, sw) => {
    const d = node("div");
    d.append(node("small", "", label));
    if (sw) d.append(node("span", `sw2 c-${sw}`));
    d.append(text);
    return d;
  };

  const draw = (p) => {
    out.replaceChildren();
    const mir = node("div", "mir");
    for (const sg of p.segs || []) {
      if (!sg.kind) {
        mir.append(sg.text);
        continue;
      }
      const t = node("span", `tk ${sg.kind}`, sg.text);
      t.dataset.tip = sg.kind;
      mir.append(t);
    }
    out.append(mir);
    if (p.ok) {
      const pv = node("div", "pv");
      pv.append(field("title", p.title), field("category", p.label, p.category), field("when", p.when), field("repeats", p.repeat), field("alerts", p.alerts));
      out.append(pv);
      if (p.next?.length) {
        const nx = node("div", "nx");
        nx.append(node("small", "", "next"));
        for (const n of p.next) nx.append(node("span", "", n));
        out.append(nx);
      }
    } else if (p.error) {
      out.append(node("div", "err", p.error));
    }
    if (p.problems?.length) {
      const pr = node("div", "pr");
      for (const x of p.problems) pr.append(node("span", "", x));
      out.append(pr);
    }
    out.hidden = false;
    add.disabled = !p.ok;
  };

  const read = async () => {
    const q = box.value.trim();
    const mine = ++asked;
    if (!q) {
      out.hidden = true;
      add.disabled = true;
      return;
    }
    try {
      const p = await post("/events/parse", { q });
      if (mine === asked) {
        quick.elements.confirm.value = "1";
        draw(p);
      }
    } catch {
      // Without a preview the server shows its own page before adding.
      if (mine === asked) {
        quick.elements.confirm.value = "";
        add.disabled = false;
      }
    }
  };

  const hints = () => ex.classList.toggle("has", box.value !== "");

  box.addEventListener("input", () => {
    hints();
    clearTimeout(timer);
    timer = setTimeout(read, 150);
  });
  box.addEventListener("focus", () => ex.classList.add("foc"));
  box.addEventListener("blur", () => ex.classList.remove("foc"));
  // A tap on a hint would blur the box first and hide the hints under it.
  ex.addEventListener("mousedown", (e) => e.preventDefault());
  ex.addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    box.value = b.textContent;
    hints();
    box.focus();
    read();
  });

  // Sent before the preview is back, it waits for it and only adds what read.
  // A second tap or Enter while one is out is dropped, so nothing adds twice.
  let sending = false;
  const send = async () => {
    if (sending) return;
    sending = true;
    try {
      if (add.disabled) {
        clearTimeout(timer);
        await read();
        if (add.disabled) return;
      }
      if (!swap || quick.elements.confirm.value !== "1") {
        HTMLFormElement.prototype.submit.call(quick);
        return;
      }
      const back = quick.elements.back.value || "/";
      const body = new FormData(quick);
      box.disabled = true;
      add.disabled = true;
      const ok = await swap(quick.action, {
        form: quick,
        body,
        how: "replace",
        fail: () => {
          toast("Couldn't reach cron, so check the calendar before adding it again", { kind: "bad" });
          swap(back, { how: "replace" });
        },
      });
      box.disabled = false;
      if (ok) {
        box.value = "";
        hints();
        out.hidden = true;
        box.blur();
      } else {
        add.disabled = false;
      }
    } finally {
      sending = false;
    }
  };
  quick.addEventListener("submit", (e) => {
    e.preventDefault();
    send();
  });
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || !add.disabled || e.isComposing) return;
    e.preventDefault();
    if (box.value.trim()) send();
  });
}

// ------------------------------------------------------------ the event form

const evf = $("form.evf");

if (evf) {
  const el = evf.elements;
  const allDay = $("[data-allday]", evf);
  const rows = $("[data-alerts]", evf);
  const defaults = $("[data-defaults]", evf);
  const nextBox = $("[data-next]");
  const unitWords = { daily: ["day", "days"], weekly: ["week", "weeks"], monthly: ["month", "months"], yearly: ["year", "years"] };
  const dayNames = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  const nth = ["first", "second", "third", "fourth", "fifth"];
  const ord = (n) => n + (n % 100 >= 11 && n % 100 <= 13 ? "th" : ["th", "st", "nd", "rd"][n % 10] || "th");
  let timer;
  let asked = 0;

  const pick = (name) => evf.querySelector(`input[name="${name}"]:checked`)?.value || "";

  const showRow = (row) => {
    const unit = row.querySelector('select[name="alert_unit"]');
    const at = row.querySelector("[data-at]");
    at.hidden = unit.value !== "days";
    for (const o of unit.options) o.disabled = allDay.checked && o.value !== "days";
    if (allDay.checked && unit.value !== "days") {
      unit.value = "days";
      at.hidden = false;
    }
    row.querySelector("[data-remove-alert]").hidden = false;
  };

  const blank = rows.lastElementChild.cloneNode(true);

  const todoHint = $("[data-todo-hint]", evf);

  const sync = () => {
    const todo = pick("category") === "todo";
    el.date.required = !todo;
    if (todoHint) todoHint.hidden = !todo;
    for (const f of $$("[data-timed]", evf)) f.hidden = allDay.checked;
    const rep = pick("repeat");
    for (const f of $$("[data-rep-for]", evf)) f.hidden = !f.dataset.repFor.split(" ").includes(rep);
    const unit = $("[data-unit]", evf);
    if (unit) unit.textContent = unitWords[rep]?.[el.every.value.trim() === "1" ? 0 : 1] || "";
    const ends = pick("ends");
    for (const f of $$("[data-ends-for]", evf)) f.hidden = f.dataset.endsFor !== ends;
    rows.hidden = defaults?.checked || false;
    $("[data-add-alert]", evf).hidden = rows.hidden;
    const alertHint = $("[data-alert-hint]", evf);
    if (alertHint) alertHint.hidden = rows.hidden;
    for (const r of $$(".arow", rows)) showRow(r);
    const st = el.start_time.value;
    const et = el.end_time.value;
    $("[data-nextday]", evf).textContent = st && et && et < st ? "the next morning" : "";
    const d = el.date.value ? new Date(el.date.value + "T12:00:00") : null;
    if (d) {
      const dn = d.getDate();
      $('[data-words="date"]', evf).textContent = `on the ${ord(dn)}`;
      $('[data-words="nth"]', evf).textContent = `on the ${nth[Math.min(Math.floor((dn - 1) / 7), 4)]} ${dayNames[d.getDay()]}`;
      const last = new Date(d);
      last.setDate(dn + 7);
      const isLast = last.getMonth() !== d.getMonth();
      $('[data-words="last"]', evf).textContent = `on the last ${dayNames[d.getDay()]}`;
      $("[data-last]", evf).hidden = !isLast;
    }
  };

  const dates = async () => {
    const mine = ++asked;
    try {
      const res = await fetch("/events/dates", { method: "POST", credentials: "same-origin", body: new URLSearchParams(new FormData(evf)) });
      const p = await res.json();
      if (mine !== asked) return;
      nextBox.replaceChildren();
      const next2 = $("[data-next2]", evf);
      if (next2) next2.textContent = p.next?.length ? `next ${p.next.slice(0, 2).join(" · ")}` : "";
      if (p.error) {
        nextBox.append(node("p", "o-empty", p.error));
        return;
      }
      if (!p.next?.length) {
        nextBox.append(node("p", "o-empty", "No dates ahead."));
        return;
      }
      for (const n of p.next) {
        const row = node("div", "o-ev");
        row.append(node("span", "x", n));
        nextBox.append(row);
      }
    } catch {
      // the list from the page stays, which is still right for what's saved
    }
  };

  evf.addEventListener("input", () => {
    sync();
    clearTimeout(timer);
    timer = setTimeout(dates, 250);
  });
  evf.addEventListener("change", () => {
    sync();
    clearTimeout(timer);
    timer = setTimeout(dates, 100);
  });
  evf.addEventListener("click", (e) => {
    const rm = e.target.closest("[data-remove-alert]");
    if (rm) {
      rm.closest(".arow").remove();
      dates();
      return;
    }
    if (e.target.closest("[data-add-alert]")) {
      const r = blank.cloneNode(true);
      rows.append(r);
      showRow(r);
      r.querySelector("input").focus();
    }
  });
  // A double tap on Save would post twice, and the second one is refused as stale.
  evf.addEventListener("submit", () => {
    for (const b of $$('button[type="submit"]', evf)) b.disabled = true;
  });
  addEventListener("pageshow", () => {
    for (const b of $$('button[type="submit"]', evf)) b.disabled = false;
  });
  // The empty row is for posting without scripting, the button adds one here.
  rows.lastElementChild.remove();
  sync();
  dates();
}

// ------------------------------------------------------------ import

const imp = $("form[data-import-form]");

if (imp) {
  const out = $("[data-import-out]");
  const cats = ["holiday", "birthday", "event", "todo", "off", "partner"];
  let file = null;

  const send = async (dry, retag) => {
    const fd = new FormData();
    fd.append("ics", file);
    if (dry) fd.append("dry_run", "1");
    if (imp.elements.from.value) fd.append("from", imp.elements.from.value);
    if (retag && Object.keys(retag).length) fd.append("retag", JSON.stringify(retag));
    const res = await fetch("/import", { method: "POST", credentials: "same-origin", body: fd });
    const body = await res.json().catch(() => ({ error: "the answer didn't parse" }));
    if (!res.ok) throw new Error(body.error || `http ${res.status}`);
    return body;
  };

  const kv = (pairs) => {
    const dl = node("dl", "o-kv");
    for (const [k, v] of pairs) dl.append(node("dt", "", k), node("dd", "", String(v)));
    return dl;
  };

  const report = (r, dry) => {
    out.replaceChildren();
    out.hidden = false;
    const head = node("p", "", dry ? "This is what it would do. Nothing is saved yet." : "Imported. It undoes as one, here or under recent changes.");
    const counts = [
      ["new", r.new],
      ["updated", r.updated],
      ["skipped", r.skipped],
    ];
    for (const [k, v] of Object.entries(r.categories || {})) counts.push([k, v]);
    out.append(head, kv(counts));
    if (r.flagged?.length) {
      out.append(node("span", "o-lab plain o-warn", `flagged · ${r.flagged.length}`));
      const ul = node("div");
      for (const f of r.flagged) {
        const row = node("div", "o-ev");
        row.append(node("span", "t", f.date), node("span", "x", `${f.title} · ${f.why}`));
        ul.append(row);
      }
      out.append(ul);
    }
    const selects = [];
    if (dry && r.rows?.length) {
      out.append(node("span", "o-lab plain o-muted", "categories it picked, change any before importing"));
      const wrap = node("div", "o-scroll");
      const t = node("table", "o-tbl");
      const tb = node("tbody");
      for (const row of r.rows) {
        const tr = node("tr");
        const sel = node("select");
        sel.setAttribute("aria-label", `Category for ${row.title}`);
        for (const c of cats) {
          const o = node("option", "", c);
          o.value = c;
          o.selected = c === row.category;
          sel.append(o);
        }
        sel.dataset.uid = row.uid;
        sel.dataset.was = row.category;
        selects.push(sel);
        const td = node("td");
        td.append(sel);
        tr.append(node("td", "n o-muted", row.date), node("td", "", row.title), td, node("td", "o-muted", row.action || ""));
        tb.append(tr);
      }
      t.append(tb);
      wrap.append(t);
      out.append(wrap);
    }
    const bar = node("div", "o-formbar");
    if (dry) {
      const go = node("button", "o-btn o-btn-p o-btn-sm", "Import it");
      go.type = "button";
      go.addEventListener("click", async () => {
        const retag = {};
        for (const s of selects) if (s.value !== s.dataset.was) retag[s.dataset.uid] = s.value;
        go.disabled = true;
        try {
          report(await send(false, retag), false);
          toast("Imported");
        } catch (err) {
          go.disabled = false;
          toast(`Not imported, ${err.message}`, { kind: "bad" });
        }
      });
      bar.append(go);
    } else if (r.group) {
      const undo = node("button", "o-btn o-btn-sm", "Undo this import");
      undo.type = "button";
      undo.addEventListener("click", async () => {
        undo.disabled = true;
        try {
          await post("/changes/undo-group", { group: r.group });
          toast("Import undone");
          out.hidden = true;
        } catch (err) {
          undo.disabled = false;
          toast(`Couldn't undo it, ${err.message}`, { kind: "bad" });
        }
      });
      bar.append(undo);
    }
    out.append(bar);
  };

  imp.addEventListener("submit", async (e) => {
    e.preventDefault();
    file = imp.elements.ics.files[0];
    if (!file) return;
    try {
      report(await send(true), true);
    } catch (err) {
      toast(`Couldn't read it, ${err.message}`, { kind: "bad" });
    }
  });
}
