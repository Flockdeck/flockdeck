// A window out of sight does less, and catches up when it is shown again.
import { until } from "./dom.ts";
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { quietAfter, whileHidden } from "../src/app/hidden.ts";
import { createClient } from "../src/net/client.ts";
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
