// The xterm.js instances. One is kept per host terminal while the window is
// connected; its element is in the page only while it is on screen, so nothing
// can type into a terminal that cannot be seen.
import { Terminal as Xterm } from "@xterm/xterm";
import { terminalTheme } from "./theme.ts";
import { FitAddon } from "@xterm/addon-fit";
import type { ISearchOptions, SearchAddon } from "@xterm/addon-search";
import { actionFor } from "../app/shortcuts.ts";
import { changedOn } from "../settings/keys.ts";
import { isMac, onConnection } from "../app/ctx.ts";
import type { Settings, Terminal } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import type { HostStream } from "../net/transport.ts";
import { remeasureWhenLoaded } from "./fonts.ts";
import { replayGate, watchStreamEnd } from "./replay.ts";
import { watchTouch } from "./touch.ts";
import { cleanPastes, inputSender } from "./paste.ts";
import { all, type Held, type Inner } from "./held.ts";
import { fitFont } from "./fit.ts";
import { reducedMotion } from "../app/motion.ts";
import { announce } from "../app/announce.tsx";
import { linkClicks, watchFileLinks, watchLinks } from "./links.ts";
import { fileOpener } from "./files.ts";
import { terminalKey, zoomAfter, zoomsBy } from "./zoom.ts";
import { copyOrSay, pasteOrSay } from "../app/bits.tsx";
import { pastable } from "./paste.ts";
import { errorText } from "../app/errors.ts";
import { endedText } from "./Ended.tsx";

// Read at each search, as the accent is a setting. --bl holds the chosen one.
// xterm.js draws these itself, so they are the tokens' values, not var().
const decorations = (token: (name: string) => string): ISearchOptions["decorations"] => ({
  matchBackground: token("--res"),
  activeMatchBackground: token("--bl"),
  matchOverviewRuler: token("--bl"),
  activeMatchColorOverviewRuler: token("--tx-hi"),
});

function options({ terminal: t }: Settings, screenReader: boolean) {
  return {
    fontSize: t.fontSize,
    scrollback: t.scrollback,
    cursorStyle: t.cursor as "block" | "bar" | "underline",
    cursorBlink: t.cursorBlink && !reducedMotion(),
    screenReaderMode: screenReader,
  };
}

/** hidden is called when the terminal leaves the last view it was in. */
function make(app: Controller, id: string, background: "--tty" | "--ed", lineHeight: number, sayEnd: boolean, hidden: () => void): Inner {
  const css = getComputedStyle(document.documentElement);
  const token = (name: string) => css.getPropertyValue(name).trim();
  const element = document.createElement("div");
  element.className = "xterm-host";
  const term = new Xterm({
    fontFamily: token("--mono"),
    lineHeight,
    ...options(app.state.settings, app.state.screenReader),
    allowProposedApi: true, // the search addon's match decorations
    theme: terminalTheme(token, background),
  });
  // Drag to scroll, and pastes without control keys. The listeners go with the element.
  const touch = watchTouch(element, term);
  cleanPastes(element, term, (size, paste) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: "Paste this much?",
        text: `The paste is ${size}. It goes to the terminal as if typed, all of it, and a program reading it takes it as one input.`,
        action: "Paste",
        busy: "Pasting...",
        run: async () => paste(),
      },
    }),
  );
  const fit = new FitAddon();
  term.loadAddon(fit);
  // Find in a terminal loads its addon the first time it is used.
  const matchListeners = new Set<(index: number, count: number) => void>();
  let searching: Promise<SearchAddon> | undefined;
  const searchAddon = () =>
    (searching ??= import("@xterm/addon-search").then(({ SearchAddon }) => {
      const search = new SearchAddon();
      term.loadAddon(search);
      search.onDidChangeResults((r) => matchListeners.forEach((l) => l(r.resultIndex, r.resultCount)));
      return search;
    }));
  // Disposed with the terminal.
  const clicks = linkClicks(isMac());
  term.options.linkHandler = watchLinks(term, clicks).handler;
  watchFileLinks(term, clicks, fileOpener(app, id));

  const errors = new Set<(m: string | undefined) => void>();
  let error: string | undefined;
  const fail = (message: string | undefined) => {
    error = message;
    errors.forEach((l) => l(message));
  };

  let stream: HostStream | undefined;
  const readies = new Set<() => void>();
  const endings = new Set<() => void>();
  let ended = false;
  // The PTY's size, and the window that chose it. The window that typed last
  // sizes a terminal; the others show its columns without sending a size.
  let size: { cols: number; rows: number } | undefined;
  let sizedBy: string | undefined;
  const sizer = () => sizedBy === app.windowId;
  // The text size this window would use, before any fitting, and how far
  // Ctrl and the wheel moved it from the setting.
  let base = app.state.settings.terminal.fontSize;
  let zoom = 0;
  const elsewheres = new Set<(elsewhere: boolean) => void>();
  let elsewhere = false;
  const tellElsewhere = () => {
    const now = !!sizedBy && !sizer();
    if (now === elsewhere) return;
    elsewhere = now;
    elsewheres.forEach((l) => l(now));
  };
  let replay = replayGate(Infinity); // until the attach says how much
  let opened = false;
  let views = 0;
  // Over the relay a terminal in no view takes no output: holding a chunk
  // holds its credit, so the host stops after one window. Past that it keeps
  // only the latest output for this device, which arrives once it is shown.
  let inView: { promise: Promise<void>; resolve: () => void } | undefined;
  const outOfView = () => {
    if (!app.transport.remote || inView) return;
    let resolve = () => {};
    inView = { promise: new Promise<void>((r) => (resolve = r)), resolve };
  };
  outOfView();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;

  // Application keys go to the page's handler, everything else to the CLI.
  term.attachCustomKeyEventHandler((e) => {
    // On a Mac a terminal never gets Cmd, so the app takes it as it takes Alt.
    if ((e.altKey || (isMac() && e.metaKey)) && actionFor(e, "terminal", isMac(), changedOn(app.state.settings))) return false;
    // F6 and Shift+F6 leave the terminal for the next region.
    if (e.key === "F6" && !e.ctrlKey && !e.altKey && !e.metaKey) return false;
    // Ctrl+C copies only when text is selected.
    if (e.ctrlKey && e.code === "KeyC" && term.hasSelection()) return false;
    const clip = terminalKey(e, isMac());
    // The phone draws its own Find, and no command box.
    if (clip === "find" && app.showing) return true;
    if (clip) {
      if (e.type === "keydown") {
        e.preventDefault();
        const say = (s: string) => app.say(s);
        if (clip === "find") app.store.set({ command: { chip: "Everything", find: true, term: id } });
        else if (clip === "copy") {
          if (term.hasSelection()) void copyOrSay(term.getSelection(), say);
        } else if (!app.readOnly) pasteOrSay((data) => term.paste(pastable(data)), say);
      }
      return false;
    }
    return true;
  });

  // Ctrl and the wheel zoom this window's text, before xterm scrolls.
  const setZoom = (next: number) => {
    if (next === zoom) return;
    zoom = next;
    base = app.state.settings.terminal.fontSize + zoom;
    fitNow();
    if (element.isConnected) sendSize();
    app.say(`Terminal text ${base} px`);
  };
  element.addEventListener(
    "wheel",
    (e) => {
      if (!zoomsBy(e, isMac()) || app.state.width === "phone") return;
      e.preventDefault();
      e.stopPropagation();
      setZoom(zoomAfter(zoom, app.state.settings.terminal.fontSize, e.deltaY));
    },
    { capture: true, passive: false },
  );

  // Sends this window's size, once it is the one that sizes the terminal.
  const sendSize = (claim = false) => {
    if (app.readOnly || !size || !sizer()) return;
    if (!claim && term.cols === size.cols && term.rows === size.rows) return;
    size = { cols: term.cols, rows: term.rows };
    void app.transport.call("term.resize", { id, ...size, by: app.windowId }).catch(() => {});
  };
  // Typing makes this window the one that sizes the terminal. Once it does,
  // the ResizeObserver follows its box: fitting on every key read the box's
  // computed size, a layout of the page after the echo of the key before.
  const takeSize = () => {
    if (app.readOnly || !size || sizer()) return;
    sizedBy = app.windowId;
    fitNow();
    sendSize(true);
    tellElsewhere();
  };
  const offResized = app.transport.on("term.resized", (r) => {
    if (r.id !== id) return;
    size = { cols: r.cols, rows: r.rows };
    sizedBy = r.by;
    fitNow();
    tellElsewhere();
  });

  const input = inputSender(
    (data) => app.transport.call("term.input", { id, data }),
    (e) => fail(errorText(e, app.machine)),
  );
  // xterm sends a key, a paste or a click at once, as the event is handled,
  // and answers a query in the output, such as where the cursor is, as it
  // writes that output. Both come to onData. An answer is no one typing: every
  // window showing the terminal answered, so the program read each answer
  // once per window, and each window took the terminal's size from the
  // others as it did, a phone and a desk resizing it in turn at every query.
  let acting = 0;
  const act = () => {
    acting++;
    setTimeout(() => acting--);
  };
  for (const type of ["keydown", "keypress", "paste", "input", "compositionend", "mousedown", "mouseup", "mousemove", "wheel", "touchstart", "touchend", "focus", "blur"]) {
    element.addEventListener(type, act, { capture: true });
  }
  const paste = term.paste.bind(term);
  term.paste = (data) => {
    acting++;
    try {
      paste(data);
    } finally {
      acting--;
    }
  };
  term.onData((data) => {
    // xterm answers the queries in the replayed output; those are old.
    if (replay.replaying || app.readOnly) return;
    if (acting === 0) {
      // The window that sizes the terminal answers; with none, each does.
      if (!sizedBy || sizer()) input(data);
      return;
    }
    takeSize();
    input(data);
  });

  let settings = app.state.settings;
  let reader = app.state.screenReader;
  const unsubscribe = app.store.subscribe(() => {
    const next = app.state.settings;
    if (next === settings && app.state.screenReader === reader) return;
    const sameSize = next.terminal.fontSize === settings.terminal.fontSize;
    settings = next;
    reader = app.state.screenReader;
    const { fontSize, ...rest } = options(next, reader);
    Object.assign(term.options, rest);
    // The accent is one of its colours, read again from the page.
    term.options.theme = terminalTheme((name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim(), background);
    // The phone picks its own text size.
    if (!sameSize && app.state.width !== "phone") {
      base = fontSize + zoom;
      fitNow();
      if (element.isConnected) sendSize();
    }
  });

  // The window that sizes the terminal fits it to its box. Another shows the
  // PTY's columns and rows, shrinking its text to fit them across.
  const fitNow = () => {
    if (!element.isConnected || element.clientWidth === 0 || element.clientHeight === 0) return;
    term.options.fontSize = base;
    if (!size || sizer()) return fit.fit();
    const fitted = fit.proposeDimensions();
    if (!fitted) return;
    term.options.fontSize = fitFont(base, fitted.cols, size.cols);
    if (term.cols !== size.cols || term.rows !== size.rows) term.resize(size.cols, size.rows);
  };

  // again: the screen is drawn anew from the replay, once it starts to arrive.
  const attach = (again: boolean) => {
    let wanted = true;
    stopAttach = () => (wanted = false);
    app.transport.call("term.attach", { id }).then(
      (r) => {
        if (disposed || !wanted) return;
        const t: Terminal = r.terminal;
        size = { cols: t.cols, rows: t.rows };
        sizedBy = t.sizedBy;
        tellElsewhere();
        const s = (stream = app.transport.stream(r.stream));
        fail(undefined);
        readies.forEach((l) => l());
        // The box may have been measured while there was no size to compare.
        fitNow();
        sendSize();
        const gate = (replay = replayGate(r.replay));
        let clean = again;
        const show = (chunk: Uint8Array) =>
          new Promise<void>((done) => {
            const length = chunk.length;
            const write = () =>
              term.write(chunk, () => {
                gate.written(length);
                done();
              });
            if (!clean) return write();
            clean = false;
            // xterm may still hold output of the old stream, which the
            // replay repeats: the screen is cleared once that is written.
            term.write("", () => {
              term.reset();
              write();
            });
          });
        // A quiet window, or a remote terminal in no view, writes nothing to
        // xterm until it is shown: holding a chunk holds its credit, so the
        // host stops sending once the stream's window is full, and goes on
        // once the chunk is written.
        const waiting = () => inView?.promise ?? app.whenShown();
        const shown = async (wait: Promise<void>, chunk: Uint8Array): Promise<void> => {
          await wait;
          const again = waiting();
          return again ? shown(again, chunk) : show(chunk);
        };
        s.onData((chunk) => {
          const wait = waiting();
          return wait ? shown(wait, chunk) : show(chunk);
        });
        watchStreamEnd(s, () => disposed || stream !== s, {
          // The tab stays until it is closed, so it says why nothing answers.
          // A shell or run that ends is said, in screen reader mode or not;
          // a session's end is said by its state.
          ended: () => {
            term.write("\r\n\x1b[2m[The process has ended]\x1b[0m\r\n");
            ended = true;
            endings.forEach((l) => l());
            if (sayEnd) announce(endedText(t.title, app.nextStep(id)));
          },
          // Attaching again starts from the replay, so the screen is cleared
          // once what was already given to xterm has been written.
          reset: () => {
            replay = replayGate(Infinity);
            term.write("", () => {
              if (disposed || stream !== s) return;
              term.reset();
              attach(false);
            });
          },
        });
      },
      (e: unknown) => wanted && fail(errorText(e, app.machine)),
    );
  };
  let stopAttach = () => {};
  attach(false);

  return {
    id,
    element,
    term,
    mount(container) {
      views++;
      inView?.resolve();
      inView = undefined;
      container.appendChild(element);
      if (!opened) {
        term.open(element);
        term.textarea?.setAttribute("aria-label", "Terminal input");
        opened = true;
      }
      const observer = new ResizeObserver(() => {
        // Resize is sent after dragging stops.
        clearTimeout(timer);
        timer = setTimeout(() => {
          fitNow();
          sendSize();
        }, 150);
      });
      observer.observe(container);
      fitNow();
      void remeasureWhenLoaded(document.fonts, term.options).then(
        () => {
          if (disposed || !element.isConnected) return;
          fitNow();
          sendSize();
        },
        () => {}, // the fallback font stays, and its measure is right
      );
      fail(error);
      let out = false;
      return () => {
        if (out) return;
        out = true;
        observer.disconnect();
        clearTimeout(timer);
        element.remove();
        if (--views === 0) {
          outOfView();
          hidden();
        }
      };
    },
    shown: () => views > 0,
    zoomed: () => zoom !== 0,
    resetZoom: () => setZoom(0),
    setFontSize(px) {
      if (base === px) return;
      base = px;
      fitNow();
      if (element.isConnected) sendSize();
    },
    takeSize,
    onSizedElsewhere(listener) {
      elsewheres.add(listener);
      listener(elsewhere);
      return () => void elsewheres.delete(listener);
    },
    find(query, back) {
      const found = { decorations: decorations(token) };
      void searchAddon().then((search) => {
        if (disposed) return;
        if (back) search.findPrevious(query, found);
        else search.findNext(query, found);
      });
    },
    selectByTouch: (on) => touch.select(on),
    onMatches(listener) {
      matchListeners.add(listener);
      return () => void matchListeners.delete(listener);
    },
    onError(listener) {
      errors.add(listener);
      listener(error);
      return () => void errors.delete(listener);
    },
    onReady(listener) {
      readies.add(listener);
      if (stream) listener();
      return () => void readies.delete(listener);
    },
    onEnded(listener) {
      endings.add(listener);
      if (ended) listener();
      return () => void endings.delete(listener);
    },
    reattach() {
      if (disposed) return;
      stopAttach();
      stream?.cancel();
      stream = undefined;
      fail(undefined);
      attach(true);
    },
    dispose() {
      disposed = true;
      unsubscribe();
      offResized();
      clearTimeout(timer);
      stream?.cancel();
      element.remove();
      term.dispose();
    },
  };
}

/** The terminal of this id, attached on first use and again after a reconnect. */
export function terminal(app: Controller, id: string, kind: "claude" | "shell"): Held {
  let held = all.get(app);
  if (!held) {
    const map = new Map<string, Inner>();
    all.set(app, (held = map));
    const clear = () => {
      map.forEach((t) => t.dispose());
      map.clear();
    };
    // The streams of the old connection are gone.
    let was = app.transport.state.status;
    const unwatch = app.transport.watchState((s) => {
      const what = onConnection(was, s.status);
      was = s.status;
      if (what === "clear") clear();
      else if (what === "reattach") map.forEach((t) => t.reattach());
    });
    app.onTerminalGone((gone) => {
      if (gone !== undefined) {
        map.get(gone)?.dispose();
        map.delete(gone);
        return;
      }
      unwatch();
      clear();
      all.delete(app);
    });
  }
  const kept = held;
  let t = held.get(id);
  if (!t) t = make(app, id, kind === "claude" ? "--tty" : "--ed", kind === "claude" ? 1.2 : 1.27, kind === "shell", () => letGoOfHidden(kept));
  // Last in the map, as the one asked for last.
  held.delete(id);
  held.set(id, t);
  letGoOfHidden(held, id);
  return t;
}

/**
 * How many terminals not in any view are kept, those shown last. Each holds
 * its scrollback, 10,000 lines by default and some 14 MB at 120 columns, so a
 * window that had shown 30 sessions' terminals would hold them all. One let
 * go of is attached again when it is next shown, from the host's replay.
 */
export const keptHidden = 8;

/** Disposes the terminals not in a view beyond keptHidden, those asked for longest ago first, never keep. */
function letGoOfHidden(held: Map<string, Inner>, keep?: string): void {
  const hidden = [...held.values()].filter((t) => t.id !== keep && !t.shown());
  for (const t of hidden.slice(0, Math.max(0, hidden.length - keptHidden))) {
    t.dispose();
    held.delete(t.id);
  }
}
