// The home page's two scripts: the hero deck, then the install tabs and copy
// buttons. A file of its own, not inline, so the content policy can be
// script-src 'self' with no hashes to keep in step with the page.

// The deck runs a scripted turn: three sessions typing, one of them stopping
// to ask. It is a loop rather than a one-off because the moment that matters —
// a pane going amber — should not be something a visitor can arrive too late
// to see.
//
// Nothing here is load-bearing. The markup already shows a finished deck, so a
// visitor with scripting off, or with motion turned down, loses the typing and
// keeps the picture.
(function () {
  var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  function term(id) { return document.querySelector('[data-term="' + id + '"]'); }

  // Each terminal's lines, read out of the markup with how long each waits.
  var SCRIPT = {};
  ["api", "ui", "docs"].forEach(function (id) {
    var t = term(id);
    if (!t) return;
    var at = (t.getAttribute("data-at") || "").split(" ");
    SCRIPT[id] = t.innerHTML.split("\n").map(function (l, i) { return [l, +at[i] || 0]; });
  });
  function pane(id) { return document.querySelector('[data-pane="' + id + '"]'); }
  function tabDot(id) { return document.querySelector('[data-tab="' + id + '"]'); }

  function setDot(el, cls, glyph) {
    if (!el) return;
    el.className = "dot " + cls;
    el.textContent = glyph;
  }

  function setPaneState(id, cls, glyph) {
    var p = pane(id);
    if (!p) return;
    p.classList.toggle("is-waiting", cls === "waiting");
    setDot(p.querySelector(".pane-head .dot"), cls, glyph);
    setDot(tabDot(id), cls, glyph);
    tally();
  }

  // The counts are the panes' own dots, counted, so the two cannot disagree.
  function tally() {
    ["waiting", "working"].forEach(function (cls) {
      var b = document.querySelector('[data-tally="' + cls + '"]');
      if (b) b.textContent = document.querySelectorAll("#deck .pane-head .dot." + cls).length;
    });
  }

  // The finished state, which is also what the page shows when it does not run.
  function settle() {
    for (var id in SCRIPT) {
      var t = term(id);
      if (t) t.innerHTML = SCRIPT[id].map(function (l) { return l[0]; }).join("\n");
    }
    setPaneState("api", "working", "●");
    setPaneState("ui", "waiting", "▲");
    setPaneState("docs", "idle", "●");
  }

  if (reduced) { settle(); return; }

  var timers = [];
  function after(ms, fn) { timers.push(setTimeout(fn, ms)); }
  function clear() { timers.forEach(clearTimeout); timers = []; }

  function play(id, whenDone) {
    var lines = SCRIPT[id], t = term(id), elapsed = 0;
    if (!t) return;
    t.innerHTML = "";
    lines.forEach(function (line, i) {
      elapsed += line[1];
      after(elapsed, function () {
        t.innerHTML = lines.slice(0, i + 1).map(function (l) { return l[0]; }).join("\n") +
          (i === lines.length - 1 ? "" : '\n<span class="caret"></span>');
        if (i === lines.length - 1 && whenDone) whenDone();
      });
    });
    return elapsed;
  }

  function run() {
    clear();
    ["api", "ui", "docs"].forEach(function (id) { setPaneState(id, "working", "●"); });

    play("api");
    play("docs", function () { setPaneState("docs", "idle", "●"); });
    play("ui", function () { setPaneState("ui", "waiting", "▲"); });

    // Long enough to sit on the finished picture before going round again.
    after(9000, run);
  }

  // Nothing animates while the deck is out of sight: not before it has been
  // seen, so a visitor who scrolls straight past has not missed it, and not
  // after it has been scrolled away or its tab put in the background, where a
  // loop that goes round every nine seconds would otherwise go on for as long
  // as the page is open.
  var deck = document.getElementById("deck");
  if (!deck || !("IntersectionObserver" in window)) { run(); return; }

  var inView = false, playing = false;
  function update() {
    var want = inView && !document.hidden;
    if (want === playing) return;
    playing = want;
    if (want) { run(); } else { clear(); settle(); }
  }
  new IntersectionObserver(function (entries) {
    entries.forEach(function (e) { inView = e.isIntersecting; });
    update();
  }, { threshold: 0.25 }).observe(deck);
  document.addEventListener("visibilitychange", update);
  settle();
})();

// Install tabs and copy buttons. Both are conveniences over markup that
// already works: without this script every command is listed and can be
// selected and copied by hand.
(() => {
  const tabs = document.querySelector(".os-tabs");
  const panels = document.querySelectorAll(".os");
  const platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
  if (tabs && panels.length) {
    const buttons = [...tabs.querySelectorAll("button")];
    // Only the selected tab is in the Tab order; the arrow keys move between
    // them, which is how a screen reader user expects a tab list to behave.
    const show = (os, focus) => {
      panels.forEach((p) => { p.hidden = p.dataset.os !== os; });
      buttons.forEach((b) => {
        const on = b.dataset.os === os;
        b.setAttribute("aria-selected", String(on));
        b.tabIndex = on ? 0 : -1;
        if (on && focus) b.focus();
      });
    };
    // The panels are only tab panels once the tabs are showing; without this
    // script they are two plain sections, each with its own label.
    panels.forEach((p) => {
      p.setAttribute("role", "tabpanel");
      p.setAttribute("aria-labelledby", "os-tab-" + p.dataset.os);
    });
    tabs.hidden = false;
    document.body.classList.add("has-os-tabs");
    tabs.addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) show(b.dataset.os); });
    tabs.addEventListener("keydown", (e) => {
      const at = buttons.indexOf(document.activeElement);
      if (at < 0 || (e.key !== "ArrowLeft" && e.key !== "ArrowRight")) return;
      e.preventDefault();
      const next = buttons[(at + (e.key === "ArrowRight" ? 1 : buttons.length - 1)) % buttons.length];
      show(next.dataset.os, true);
    });
    show(/win/i.test(platform) ? "windows" : "unix");
  }

  if (!navigator.clipboard) return;
  document.querySelectorAll("#install pre, #remote pre").forEach((pre) => {
    const code = pre.querySelector("code");
    if (!code) return;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy";
    btn.textContent = "Copy";
    // Comments are for reading, not for pasting into a shell.
    const text = [...code.childNodes].filter((n) => !(n.classList && n.classList.contains("c"))).map((n) => n.textContent).join("").replace(/[ \t]+$/gm, "");
    // Five buttons all called "Copy" tell a screen reader user nothing about
    // which command each one takes, so each is named after its first line.
    const label = "Copy " + text.trim().split("\n")[0];
    btn.setAttribute("aria-label", label);
    btn.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(text);
        btn.textContent = "Copied";
      } catch {
        // Telling somebody to press the copy keys is only any use with
        // something selected for them to copy.
        getSelection().selectAllChildren(code);
        btn.textContent = /mac/i.test(platform) ? "Press ⌘C" : "Press Ctrl+C";
      }
      setTimeout(() => { btn.textContent = "Copy"; }, 1600);
    });
    pre.classList.add("has-copy");
    pre.append(btn);
  });
})();
