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

test("a browser's notification of sessions that may be stuck is taken back once each works again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const since = new Date().toISOString();
  const a = host.addSession(p.id, "Fix the form", { state: "working", stuckSince: since });
  const b = host.addSession(p.id, "Write the docs", { state: "working", stuckSince: since });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  let cleared = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => true, clear: () => cleared++ };
  app.setNotify({ browser: true });
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  host.setSession(a.id, { stuckLong: true });
  host.setSession(b.id, { stuckLong: true });
  await until(() => app.state.toast?.text.startsWith("2 sessions") === true);
  host.setSession(a.id, { stuckLong: false, stuckSince: undefined });
  await until(() => !app.state.sessions!.find((s) => s.id === a.id)!.stuckLong);
  assert.equal(cleared, 0, "it still stands for the other");
  host.setSession(b.id, { stuckLong: false, stuckSince: undefined });
  await until(() => cleared === 1);
});

test("with several projects open, a notice names the session's project", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const o = host.addProject("orchard", "/o");
  const api = host.addProject("api", "/api");
  host.addSession(o.id, "Lead", { state: "working" });
  const docs = host.addSession(api.id, "Docs", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2 && (app.state.projects?.length ?? 0) === 2);
  host.setSession(docs.id, { state: "waiting", waitingFor: "question" });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "Docs in api asked a question");
});

test("a system notification names the session only once Show session names is on", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const a = host.addSession(p.id, "Docs", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  // System notifications are kept apart by a few seconds: the clock jumps past that.
  const real = Date.now.bind(Date);
  let skew = 0;
  t.mock.method(Date, "now", () => real() + skew);
  const said: (string | undefined)[] = [];
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: (_click, text) => (said.push(text), true) };
  app.setNotify({ browser: true, inApp: false });
  await until(() => (app.state.sessions?.length ?? 0) === 1);
  assert.equal(app.state.notify.names, false, "off unless asked for");
  host.setSession(a.id, { state: "waiting", waitingFor: "question" });
  await until(() => said.length === 1);
  assert.equal(said[0], undefined, "the fixed text");
  host.setSession(a.id, { state: "working" });
  await until(() => app.state.sessions![0]!.state === "working");
  app.setNotify({ names: true });
  skew += 10_000;
  host.setSession(a.id, { state: "waiting", waitingFor: "question" });
  await until(() => said.length === 2);
  assert.equal(said[1], "Docs asked a question");
});
