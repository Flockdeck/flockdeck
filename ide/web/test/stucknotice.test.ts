// A session the host marks as maybe stuck for ten minutes needs the person,
// as the desktop app's notification and a phone's push already say: the
// window tells it too, in a notice and, when away, the system's.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { deskController } from "./deskapp.ts";
import { until } from "./dom.ts";

test("a session marked as maybe stuck is told once, says what to do, and several together are one notice", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const since = new Date().toISOString();
  const a = host.addSession(p.id, "Fix the form", { state: "working", stuckSince: since });
  const b = host.addSession(p.id, "Write the docs", { state: "working", stuckSince: since });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  app.setNotify({ browser: true });
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  assert.equal(app.state.toast, undefined, "the first ten minutes are the list's to show");

  host.setSession(a.id, { stuckLong: true });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "Fix the form may be stuck: restart it to resume its conversation");
  assert.equal(app.state.toast!.sessionId, a.id);
  assert.ok(!app.state.toast!.waiting, "it still works, so the notice is not taken back at its next event");
  assert.equal(shown, 1);

  // Another event while still marked tells nothing new.
  host.setSession(a.id, { stuckLong: true, background: 1 });
  await until(() => app.state.sessions!.find((s) => s.id === a.id)!.background === 1);
  assert.equal(app.state.toast!.text, "Fix the form may be stuck: restart it to resume its conversation");

  host.setSession(b.id, { stuckLong: true });
  await until(() => app.state.toast!.text.startsWith("2 sessions"));
  assert.equal(app.state.toast!.text, "2 sessions may be stuck: Fix the form and Write the docs");
  assert.equal(shown, 1, "one system notification for the burst");
});
