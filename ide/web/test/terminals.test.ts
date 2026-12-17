// A terminal: what it does when the connection under it changes, while its
// replay is written and once its font has loaded, its zoom, copy and paste
// keys, and the colours it takes from the editor.
import { until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { nextEpoch, onConnection } from "../src/app/ctx.ts";
import type { ConnectionState } from "../src/net/transport.ts";
import { remeasureWhenLoaded } from "../src/term/fonts.ts";
import { replayGate } from "../src/term/replay.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { keptHidden, terminal } from "../src/term/terminals.ts";
import { FileNames } from "../src/term/files.ts";
import { all } from "../src/term/held.ts";
import { terminalKey, zoomAfter, zoomMax, zoomMin, zoomsBy } from "../src/term/zoom.ts";
import { terminalTheme } from "../src/term/theme.ts";
import { terminalItems } from "../src/term/menu.ts";

const connected = (): ConnectionState => ({ status: "connected", hello: {} as never });
const away: ConnectionState = { status: "disconnected", attempt: 1, lastSeen: undefined, retryAt: new Date() };

test("a socket replaced while connected attaches the terminals again in place", () => {
  assert.equal(onConnection("connected", "connected"), "reattach");
  assert.equal(onConnection("disconnected", "connected"), "clear");
  assert.equal(onConnection("connecting", "connected"), "clear");
  assert.equal(onConnection("connected", "disconnected"), undefined);
  // The view is drawn again only after the window was away.
  assert.equal(nextEpoch(3, connected(), connected()), 3);
  assert.equal(nextEpoch(3, away, connected()), 4);
  assert.equal(nextEpoch(3, connected(), away), 3);
});

test("input stays held until the whole replay is written", () => {
  const gate = replayGate(100);
  gate.written(64);
  assert.ok(gate.replaying);
  gate.written(36);
  assert.ok(!gate.replaying);
  assert.ok(!replayGate(0).replaying);
});

test("a terminal is measured again once its font has loaded", async () => {
  const set: string[] = [];
  let family = '"Red Hat Mono", Consolas, monospace';
  const options = {
    fontSize: 12.5,
    get fontFamily() {
      return family;
    },
    set fontFamily(v: string) {
      set.push((family = v));
    },
  };
  let loaded = () => {};
  const asked: string[] = [];
  const done = remeasureWhenLoaded({ load: (f) => (asked.push(f), new Promise<void>((r) => (loaded = r))) }, options);
  assert.deepEqual(asked, ['12.5px "Red Hat Mono", Consolas, monospace']);
  assert.deepEqual(set, []);
  loaded();
  await done;
  // xterm ignores an option set to what it already is.
  assert.deepEqual(set, ["monospace", '"Red Hat Mono", Consolas, monospace']);
});

test("attaching again on a replaced socket draws the screen once, with no output from before the replay left over", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const held = terminal(app, s.termId!, "claude");
  await new Promise<void>((r) => held.onReady(r));
  const lines = () => {
    const b = held.term.buffer.active;
    return Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).filter((l) => l);
  };
  // The replay and new output still waiting in xterm when the socket is replaced.
  host.output(s.termId!, "one\r\n");
  await until(() => true);
  all.get(app)!.get(s.termId!)!.reattach();
  await until(() => lines().includes("> one"));
  await new Promise((r) => setTimeout(r, 50));
  assert.deepEqual(lines(), ["claude: Moves", "> one"]);
});

test("the file lists of checkouts not asked about for a while are let go, and a fresh one is used", async () => {
  let now = 0;
  const asked: string[] = [];
  const call = async (_method: string, p: { checkout: string }) => (asked.push(p.checkout), { paths: ["a.ts"] });
  const names = new FileNames({ call } as never, () => now);
  await names.names("p", "/wt/one");
  now += 10_000;
  await names.names("p", "/wt/two");
  assert.equal(names.size, 2);
  // An ended session's worktree is asked about no more.
  now += 25_000;
  await names.names("p", "/wt/three");
  assert.equal(names.size, 2, "the list read 35 seconds ago goes");
  await names.names("p", "/wt/two");
  assert.deepEqual(asked, ["/wt/one", "/wt/two", "/wt/three"], "the list read 25 seconds ago is used without asking again");
});

test("a window keeps the hidden terminals it showed last, never a shown one, and attaches one it let go of again", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const ids = Array.from({ length: keptHidden + 3 }, (_, i) => host.addSession(p.id, `S${i}`, { state: "working" }).termId!);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const box = window.document.createElement("div");
  window.document.body.append(box);
  const show = async (id: string) => {
    const held = terminal(app, id, "claude");
    const hide = held.mount(box as unknown as HTMLElement);
    await new Promise<void>((r) => held.onReady(r));
    return { held, hide };
  };
  const onScreen = await show(ids[0]!);
  for (const id of ids.slice(1)) (await show(id)).hide();
  const held = all.get(app)!;
  assert.equal(held.size, keptHidden + 1, "the hidden ones shown last, and the one on screen");
  assert.ok(held.has(ids[0]!), "the terminal on screen is kept, though shown first");
  assert.ok(!held.has(ids[1]!) && held.has(ids.at(-1)!));
  onScreen.hide();
  // One let go of shows its output again, from the host's replay.
  host.output(ids[1]!, "later\r\n");
  const again = await show(ids[1]!);
  const b = again.held.term.buffer.active;
  await until(() => Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).some((l) => l.includes("later")));
  again.hide();
});

test("Ctrl and the wheel zoom a terminal within its limits, and Ctrl+Shift+C, V and F copy, paste and find", () => {
  assert.equal(zoomAfter(0, 14, -100), 1, "up is bigger");
  assert.equal(zoomAfter(0, 14, 100), -1);
  assert.equal(zoomAfter(zoomMax - 14, 14, -100), zoomMax - 14, "no bigger than the largest");
  assert.equal(zoomAfter(zoomMin - 14, 14, 100), zoomMin - 14);
  assert.ok(zoomsBy({ ctrlKey: true, metaKey: false }, false));
  assert.ok(zoomsBy({ ctrlKey: false, metaKey: true }, true));
  assert.ok(!zoomsBy({ ctrlKey: false, metaKey: true }, false));
  const k = (code: string, shift = true) => ({ code, ctrlKey: true, shiftKey: shift, altKey: false, metaKey: false });
  assert.equal(terminalKey(k("KeyC"), false), "copy");
  assert.equal(terminalKey(k("KeyV"), false), "paste");
  assert.equal(terminalKey(k("KeyC", false), false), undefined, "Ctrl+C is the program's");
  assert.equal(terminalKey(k("KeyC"), true), undefined, "a Mac copies with Cmd");
  // Find in terminal from the terminal itself, as other terminals have it.
  assert.equal(terminalKey(k("KeyF"), false), "find");
  assert.equal(terminalKey(k("KeyF", false), false), undefined, "Ctrl+F is the program's");
  assert.equal(terminalKey({ code: "KeyF", ctrlKey: false, shiftKey: false, altKey: false, metaKey: true }, true), "find", "Cmd+F on a Mac");
  assert.equal(terminalKey({ code: "KeyF", ctrlKey: true, shiftKey: false, altKey: false, metaKey: false }, true), undefined, "Ctrl+F on a Mac is the program's");
});

test("a terminal zoomed in its window offers to reset its text size", () => {
  const term = { getSelection: () => "", paste: () => {}, selectAll: () => {}, clear: () => {}, focus: () => {} };
  const app = { readOnly: false, say: () => {} };
  let reset = 0;
  assert.ok(!terminalItems(app, { term, zoomed: () => false, resetZoom: () => reset++ }).some((i) => i.label === "Reset text size"));
  const item = terminalItems(app, { term, zoomed: () => true, resetZoom: () => reset++ }).find((i) => i.label === "Reset text size")!;
  item.run();
  assert.equal(reset, 1);
});

test("a terminal names its colours from the editor's: errors red, success green, links blue", () => {
  const tokens: Record<string, string> = { "--tty": "#0c0d0f", "--term": "#d6d6d2", "--bad": "#ff8a7c", "--ok": "#7fd1a3", "--y": "#ffd21f", "--bl": "#5b83ff", "--lk": "#9fb6ff", "--com": "#8e9198", "--tx": "#e9e9e6", "--sel": "#2f3d6b" };
  const theme = terminalTheme((n) => tokens[n]!, "--tty");
  assert.equal(theme.background, "#0c0d0f");
  assert.equal(theme.red, tokens["--bad"]);
  assert.equal(theme.green, tokens["--ok"]);
  assert.equal(theme.brightBlue, tokens["--lk"]);
  assert.equal(theme.brightBlack, tokens["--com"]);
});

test("a query in a terminal's output is answered once, by the window that sizes it, and moves no size", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const desk = deskController(createClient(host.connect), memoryStorage());
  const phone = deskController(createClient(host.connect), memoryStorage());
  t.after(() => {
    for (const app of [desk, phone]) app.dispose(), app.transport.close();
  });
  await until(() => desk.state.conn.status === "connected" && phone.state.conn.status === "connected");
  const fake = host.terminals.get(s.termId!)!;
  Object.assign(fake, { cols: 80, rows: 24, sizedBy: desk.windowId });
  for (const app of [desk, phone]) {
    const held = terminal(app, s.termId!, "claude");
    await new Promise<void>((r) => held.onReady(r));
  }
  host.calls.length = 0;
  fake.input = "";
  // Where is the cursor? Each xterm answers with ESC [ row ; col R.
  host.output(s.termId!, "\x1b[6n");
  await new Promise((r) => setTimeout(r, 200));
  assert.equal(fake.input.match(/\x1b\[\d+;\d+R/g)?.length ?? 0, 1, JSON.stringify(fake.input));
  assert.deepEqual(
    host.calls.filter((c) => c.method === "term.resize"),
    [],
  );
});
