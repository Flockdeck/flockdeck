// What the window keeps about sessions as they change, and across a dropped connection.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller, memoryStorage } from "../src/app/controller.ts";
import { find, tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { attachToSession, whyNoAttach } from "../src/sessions/actions.ts";

const settle = () => new Promise((r) => setTimeout(r, 30));

test("the notice that a session is waiting goes once it is not", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  host.setSession(s.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  assert.equal(app.state.toast?.sessionId, s.id);
  // Answered in the terminal, or on another device.
  host.setSession(s.id, { state: "working", waitingFor: undefined });
  await settle();
  assert.equal(app.state.toast, undefined);
  app.dispose();
});

test("a session ended while the window was away loses its tabs and terminal", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves");
  const transport = createClient(host.connect, { backoff: [0.01] });
  const app = new Controller(transport, memoryStorage());
  await settle();
  app.openSession(s.id);
  app.open({ kind: "sessionInfo", sessionId: s.id });
  const gone: (string | undefined)[] = [];
  app.onTerminalGone((id) => gone.push(id));
  host.disconnect();
  host.sessions = host.sessions.filter((x) => x.id !== s.id);
  await settle();
  await settle();
  assert.equal(app.state.conn.status, "connected");
  assert.deepEqual(app.state.sessions, []);
  assert.equal(find(app.state.layout, tabId({ kind: "session", sessionId: s.id })), undefined);
  assert.equal(find(app.state.layout, tabId({ kind: "sessionInfo", sessionId: s.id })), undefined);
  assert.deepEqual(gone, [s.termId]);
  app.dispose();
});

test("an image is not uploaded to a session that is not running, and goes to its current terminal", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  // Kept across a host restart: listed, with no process.
  const kept = host.addSession(p.id, "Kept", { termId: undefined });
  const live = host.addSession(p.id, "Live");
  const transport = createClient(host.connect);
  const calls: [string, unknown][] = [];
  const call = transport.call.bind(transport);
  transport.call = ((m: never, params: never) => (calls.push([m, params]), call(m, params))) as typeof transport.call;
  const app = new Controller(transport, memoryStorage());
  await settle();
  const png = () => new File([new Uint8Array([1, 2, 3])], "shot.png", { type: "image/png" });

  assert.match(whyNoAttach(kept) ?? "", /not running/);
  await attachToSession(app, kept, png());
  assert.ok(!calls.some(([m]) => m === "sessions.attachImage"));
  assert.match(app.state.toast?.text ?? "", /not running/);

  // Restarted while the picker was open: the path goes to the new terminal.
  const stale = { ...live };
  host.setSession(live.id, { termId: "t-new" });
  await settle();
  await attachToSession(app, stale, png());
  const typed = calls.filter(([m]) => m === "term.input").map(([, x]) => (x as { id: string }).id);
  assert.deepEqual(typed, ["t-new"]);
  app.dispose();
});
