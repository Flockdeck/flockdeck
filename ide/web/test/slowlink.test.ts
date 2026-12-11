// The window over a slow link, as the phone and the remote client reach the
// host through the relay: each round trip there costs tens to hundreds of ms,
// so what the first screen waits on is counted in round trips.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { until, window } from "./dom.ts";
import { slowLink } from "./latency.ts";

after(() => window.happyDOM.close());

const oneWay = 75;

/** A window on a host with a project and a session, over a link of oneWay ms each way. */
async function slowWindow(t: { after(f: () => unknown): void }, opts: { stored: boolean; px?: number }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  host.addSession(p.id, "Moves", { state: "working", termId: "t1" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  const link = slowLink(host.connect, oneWay);
  const storage = memoryStorage();
  if (opts.stored) storage.setItem("flockdeck.project", p.id);
  const transport = createClient(link.connect, { backoff: [0.1] });
  const app = new Controller(transport, storage, opts.px ?? 1440);
  t.after(() => (app.dispose(), transport.close()));
  return { host, p, link, app };
}

const ready = (app: Controller) => !!app.state.sessions && app.state.projectId !== undefined && typeof app.state.status === "object";

test("the first screen waits one round trip after hello for the project open last", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: true });
  await until(() => ready(app), 5000);
  const took = performance.now() - link.start;
  // Before, each read waited for the one before it: 13 round trips, 2.2 s.
  assert.equal(link.since().waves, 2, "hello, then everything else at once");
  // Opening the link, hello, the reads, and some slack.
  assert.ok(took < 2 * oneWay + 2 * (2 * oneWay) + oneWay, `${Math.round(took)} ms to the first screen`);
});

test("with no project open before, the list is read first and the project's reads follow it", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: false });
  await until(() => ready(app), 5000);
  assert.equal(link.since().waves, 3);
});

test("a window that reconnects reads everything again in one round trip after hello", { timeout: 20000 }, async (t) => {
  const { host, link, app } = await slowWindow(t, { stored: false });
  await until(() => ready(app), 5000);
  await app.buffers.open({ projectId: app.state.projectId!, checkout: "", path: "a.ts" });
  await new Promise((r) => setTimeout(r, 4 * oneWay));
  const from = performance.now();
  host.disconnect();
  await until(() => app.state.conn.status !== "connected", 5000);
  await until(() => app.state.conn.status === "connected", 5000);
  await new Promise((r) => setTimeout(r, 6 * oneWay));
  // The open file is told to its language server once it is read.
  assert.equal(link.since(from, ["lsp.sync"]).waves, 2, "hello, then the reads");
  for (const m of ["projects.list", "sessions.list", "vcs.status", "files.read"]) {
    assert.ok(link.sent.some((s) => s.at >= from && s.method === m), `${m} is read again`);
  }
});
