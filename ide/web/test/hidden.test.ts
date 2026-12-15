// A window out of sight does less, and catches up when it is shown again.
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { quietAfter, whileHidden } from "../src/app/hidden.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";

const page = () => Object.assign(new EventTarget(), { visibilityState: "visible" as string });
const set = (p: ReturnType<typeof page>, state: string) => {
  p.visibilityState = state;
  p.dispatchEvent(new Event("visibilitychange"));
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
