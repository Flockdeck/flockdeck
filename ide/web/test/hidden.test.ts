// A window out of sight does less, and catches up when it is shown again.
import { mount, settled, until } from "./dom.ts";
import { h } from "preact";
import { createStore, holdViews, releaseViews, useSelect } from "../src/app/store.ts";
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { quietAfter, whileHidden } from "../src/app/hidden.ts";
import { tick } from "../src/app/now.ts";
import { createClient, type Connect } from "../src/net/client.ts";
import { StreamWindow } from "../../proto/ts/proto.ts";
import { FakeHost } from "../src/net/fake.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { terminal } from "../src/term/terminals.ts";
import { deskController } from "./deskapp.ts";

const page = () => {
  const listeners = new Set<() => void>();
  return {
    visibilityState: "visible",
    addEventListener: (_: "visibilitychange", l: () => void) => void listeners.add(l),
    removeEventListener: (_: "visibilitychange", l: () => void) => void listeners.delete(l),
    listeners,
  };
};
const set = (p: ReturnType<typeof page>, state: string) => {
  p.visibilityState = state;
  p.listeners.forEach((l) => l());
};

test("a page goes quiet once hidden for a while, not on a quick switch, and loud when shown", (t) => {
  mock.timers.enable({ apis: ["setTimeout"] });
  t.after(() => mock.timers.reset());
  const p = page();
  const seen: string[] = [];
  const stop = whileHidden(p, { quiet: () => seen.push("quiet"), loud: () => seen.push("loud") });
  set(p, "hidden");
  mock.timers.tick(quietAfter - 1);
  set(p, "visible");
  mock.timers.tick(quietAfter);
  assert.deepEqual(seen, [], "a quick switch away and back");
  set(p, "hidden");
  mock.timers.tick(quietAfter);
  set(p, "visible");
  assert.deepEqual(seen, ["quiet", "loud"]);
  stop();
});

test("a narrowed connection names only those events, and all of them again after", async () => {
  const host = new FakeHost();
  const transport = createClient(host.connect);
  for (const e of ["session.changed", "files.changed", "lsp.diagnostics"] as const) transport.on(e, () => {});
  const named = async () => {
    await new Promise((r) => setTimeout(r, 20));
    return [...(host.wanted[0] ?? [])].sort();
  };
  while (transport.state.status !== "connected") await new Promise((r) => setTimeout(r, 5));
  transport.narrow!(["session.changed"]);
  assert.deepEqual(await named(), ["session.changed"]);
  transport.narrow!(undefined);
  assert.deepEqual(await named(), ["files.changed", "lsp.diagnostics", "session.changed"]);
  transport.close();
});

test("a quiet window's terminal takes no output until it is shown, then all of it", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const held = terminal(app, s.termId!, "claude");
  await new Promise<void>((r) => held.onReady(r));
  const text = () => {
    const b = held.term.buffer.active;
    return Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).join("\n");
  };
  let show = () => {};
  const shown = new Promise<void>((r) => (show = r));
  app.whenShown = () => shown;
  host.output(s.termId!, "while away\r\n");
  await new Promise((r) => setTimeout(r, 100));
  assert.ok(!text().includes("while away"), "nothing is written while quiet");
  app.whenShown = () => undefined;
  show();
  await until(() => text().includes("while away"));
});

// A phone that looked at a session and went back to the list was still sent
// all of its output, and that of each other session it had looked at.
test("over the relay, a terminal in no view takes one window of output, and goes on once it is shown", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  let received = 0;
  const connect: Connect = (handlers) => host.connect({ ...handlers, message: (b) => ((received += b.length), handlers.message(b)) });
  const app = deskController(createClient(connect, { remote: true }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const held = terminal(app, s.termId!, "claude");
  const box = document.createElement("div");
  document.body.append(box);
  held.mount(box)();
  await new Promise<void>((r) => held.onReady(r));
  const before = received;
  for (let k = 0; k < 64; k++) host.output(s.termId!, `${k}\r\n`.padEnd(16 * 1024, "x"));
  await new Promise((r) => setTimeout(r, 300));
  assert.ok(received - before < StreamWindow + 16 * 1024, `${received - before} bytes while in no view`);
  const unmount = held.mount(box);
  t.after(unmount);
  await until(() => received - before >= 64 * 16 * 1024);
});

test("held views draw nothing as the store changes, then once when let go, while plain listeners hear each change", async (t) => {
  const store = createStore({ waiting: 0 });
  let draws = 0;
  const Count = () => (draws++, h("p", null, String(useSelect(store, (s) => s.waiting))));
  const view = await mount(h(Count, null));
  t.after(() => view.unmount());
  const heard: number[] = [];
  store.subscribe(() => heard.push(store.get().waiting));
  const before = draws;
  holdViews();
  for (let n = 1; n <= 5; n++) await settled(() => store.set({ waiting: n }));
  assert.equal(draws, before, "nothing drawn while held");
  assert.deepEqual(heard, [1, 2, 3, 4, 5]);
  await settled(() => releaseViews());
  assert.equal(draws, before + 1);
  assert.equal(view.root.textContent, "5");
});

test("a clock stops while views are held, and tells the time at once when they are let go", (t) => {
  mock.timers.enable({ apis: ["setInterval", "Date"], now: 1_000_000 });
  t.after(() => mock.timers.reset());
  const told: number[] = [];
  const stop = tick(10_000, (now) => told.push(now));
  mock.timers.tick(10_000);
  holdViews();
  mock.timers.tick(60_000);
  assert.deepEqual(told, [1_010_000], "nothing while held");
  releaseViews();
  assert.deepEqual(told, [1_010_000, 1_070_000], "the time now, at once");
  mock.timers.tick(10_000);
  assert.deepEqual(told, [1_010_000, 1_070_000, 1_080_000]);
  stop();
});
