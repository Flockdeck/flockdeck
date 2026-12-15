// The window over a slow link, as the phone and the remote client reach the
// host through the relay: each round trip there costs tens to hundreds of ms,
// so what the first screen waits on is counted in round trips.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ReviewTool } from "../src/review/Review.tsx";
import { Review as PhoneReview } from "../src/phone/review/Review.tsx";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { mount, until } from "./dom.ts";
import { slowLink } from "./latency.ts";
import { fileKey } from "../src/files/buffers.ts";
import { methodRoles } from "../../proto/ts/proto.ts";

const oneWay = 75;

/** A window on a host with a project and a session, over a link of oneWay ms each way. */
async function slowWindow(t: { after(f: () => unknown): void }, opts: { stored: boolean; px?: number; changes?: number; host?: Partial<Pick<FakeHost, "role" | "minor">> }) {
  const host = Object.assign(new FakeHost(), opts.host);
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  host.addSession(p.id, "Moves", { state: "working", termId: "t1" });
  const changed = Array.from({ length: opts.changes ?? 1 }, (_, i) => (i === 0 ? "a.ts" : `src/f${i}.ts`));
  host.changes.set(p.id, changed.map((path) => ({ path, index: " ", worktree: "M", conflict: false })));
  const link = slowLink(host.connect, oneWay);
  const storage = memoryStorage();
  if (opts.stored) storage.setItem("flockdeck.project", p.id);
  const transport = createClient(link.connect, { backoff: [0.1] });
  const app = deskController(transport, storage, opts.px ?? 1440);
  t.after(() => (app.dispose(), transport.close()));
  return { host, p, link, app };
}

const ready = (app: Controller) => !!app.state.sessions && app.state.projectId !== undefined && typeof app.state.status === "object";

/** The methods sent in the connection's first round trip, with hello. */
const withHello = (link: ReturnType<typeof slowLink>) => link.sent.filter((s) => s.wave === 1).map((s) => s.method);

test("the first screen is read with hello for the project open last", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: true });
  await until(() => ready(app), 5000);
  // Before, each read waited for the one before it: 13 round trips, 2.2 s.
  // Then everything waited for hello's answer: 2 round trips.
  for (const m of ["hello", "projects.list", "sessions.list", "vcs.status"]) assert.ok(withHello(link).includes(m), `${m} goes with hello`);
});

test("with no project open before, the list is read with hello and the project's reads follow it", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: false });
  await until(() => ready(app), 5000);
  assert.equal(link.since().waves, 2);
});

test("from a host older than minor 5, what was sent with hello is read again after its answer", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: true, host: { minor: 4 } });
  await until(() => ready(app), 5000);
  await link.quiet();
  assert.ok(link.sent.some((s) => s.wave > 1 && s.method === "sessions.list"), "the sessions are read again");
  assert.equal(app.state.sessions?.length, 1);
});

test("a Watch connection sends no Owner-only read with hello", { timeout: 20000 }, async (t) => {
  const { link, app, host } = await slowWindow(t, { stored: true, host: { role: "watch" } });
  await until(() => ready(app), 5000);
  const owners = withHello(link).filter((m) => (methodRoles as Record<string, string>)[m] !== "watch");
  assert.deepEqual(owners, []);
  assert.ok(!host.calls.some((c) => c.method === "settings.get"), "the Owner's settings are not asked for");
});

test("a window that reconnects reads everything again in one round trip after hello", { timeout: 20000 }, async (t) => {
  const { host, link, app } = await slowWindow(t, { stored: false });
  await until(() => ready(app), 5000);
  await app.buffers.open({ projectId: app.state.projectId!, checkout: "", path: "a.ts" });
  await link.quiet();
  const from = performance.now();
  host.disconnect();
  await until(() => app.state.conn.status !== "connected", 5000);
  await until(() => app.state.conn.status === "connected", 5000);
  await link.quiet();
  // The open file is told to its language server once it is read.
  assert.equal(link.since(from, ["lsp.sync", "files.read"]).waves, 2, "hello with the lists, then the rest");
  // The open file is checked once more after the watch is there.
  assert.equal(link.since(from, ["lsp.sync"]).waves, 3);
  for (const m of ["projects.list", "sessions.list", "vcs.status", "files.read"]) {
    assert.ok(link.sent.some((s) => s.at >= from && s.method === m), `${m} is read again`);
  }
});

test("a reconnect is told a large answer is the same rather than sent it again", { timeout: 20000 }, async (t) => {
  const { host, link, app } = await slowWindow(t, { stored: true, changes: 10000 });
  await until(() => ready(app), 5000);
  await link.quiet();
  const first = link.received;
  const from = link.received;
  host.disconnect();
  await until(() => app.state.conn.status !== "connected", 5000);
  await until(() => app.state.conn.status === "connected", 5000);
  await link.quiet();
  const again = link.received - from;
  // Before, the reconnect read 10,000 changes again: as much as the first load.
  assert.ok(host.same >= 1, "git status was the same");
  assert.ok(again < first / 20, `${again} bytes on reconnecting, ${first} on opening`);
  assert.equal(typeof app.state.status === "object" && app.state.status.changes.length, 10000, "the window still has every change");
});

test("git status read again after a change that leaves it as it was comes back as the same", { timeout: 20000 }, async (t) => {
  const { host, p, link, app } = await slowWindow(t, { stored: true, changes: 10000 });
  await until(() => ready(app), 5000);
  await link.quiet();
  const reads = () => link.sent.filter((s) => s.method === "vcs.status").length;
  const before = { reads: reads(), bytes: link.received };
  host.touch(p.id, "a.ts", "y\n");
  await until(() => reads() > before.reads, 5000);
  await link.quiet();
  assert.ok(link.received - before.bytes < 2000, `${link.received - before.bytes} bytes for a status read again`);
});

test("git status read again after one more change comes back as a patch to the one held", { timeout: 20000 }, async (t) => {
  const { host, p, link, app } = await slowWindow(t, { stored: true, changes: 10000 });
  await until(() => ready(app), 5000);
  await new Promise((r) => setTimeout(r, 4 * oneWay));
  const reads = () => link.sent.filter((s) => s.method === "vcs.status").length;
  const before = { reads: reads(), bytes: link.received };
  const changes = host.changes.get(p.id)!;
  changes.splice(5000, 0, { path: "src/new.ts", index: " ", worktree: "?", conflict: false });
  host.touch(p.id, "src/new.ts", "new\n");
  await until(() => reads() > before.reads, 5000);
  await until(() => typeof app.state.status === "object" && app.state.status.changes.length === 10001, 5000);
  await new Promise((r) => setTimeout(r, 4 * oneWay));
  // Before, all 10,000 changes came again: 680 KB.
  const bytes = link.received - before.bytes;
  assert.ok(host.patched >= 1, "the status came as a patch");
  assert.ok(bytes < 2000, `${bytes} bytes for a status with one more change`);
  const status = app.state.status;
  assert.ok(typeof status === "object" && status.changes[5000]?.path === "src/new.ts" && status.changes[10000]?.path === changes[10000]!.path, "the patched status is the host's");
});

test("a patch that does not make the host's answer is not used, and the whole answer is read", { timeout: 20000 }, async (t) => {
  const { host, p, link, app } = await slowWindow(t, { stored: true, changes: 10000 });
  await until(() => ready(app), 5000);
  await new Promise((r) => setTimeout(r, 4 * oneWay));
  // As a host's bug would: the new change is left out of the patch.
  host.spoilPatch = (patch) => void (patch.splice = {});
  const reads = () => link.sent.filter((s) => s.method === "vcs.status").length;
  const before = reads();
  const changes = host.changes.get(p.id)!;
  changes.splice(5000, 0, { path: "src/new.ts", index: " ", worktree: "?", conflict: false });
  host.touch(p.id, "src/new.ts", "new\n");
  await until(() => typeof app.state.status === "object" && app.state.status.changes.length === 10001, 5000);
  assert.ok(host.patched >= 1, "a patch was sent");
  assert.ok(reads() >= before + 2, "the whole status was read after the patch");
  const status = app.state.status;
  assert.ok(typeof status === "object" && status.changes[5000]?.path === "src/new.ts");
});

test("a reconnect does not send the open files again when they have not changed", { timeout: 20000 }, async (t) => {
  const { host, p, link, app } = await slowWindow(t, { stored: true });
  await until(() => ready(app), 5000);
  for (let i = 0; i < 20; i++) host.touch(p.id, `open${i}.ts`, `${i % 10}`.repeat(50_000));
  await link.quiet();
  await Promise.all(Array.from({ length: 20 }, (_, i) => app.buffers.open({ projectId: p.id, checkout: "", path: `open${i}.ts` })));
  await link.quiet();
  const from = link.received;
  host.disconnect();
  await until(() => app.state.conn.status !== "connected", 5000);
  await until(() => app.state.conn.status === "connected", 5000);
  await until(() => link.sent.filter((s) => s.method === "files.read").length >= 40, 5000);
  await link.quiet();
  // Before, each file came again: a megabyte.
  assert.ok(link.received - from < 20_000, `${link.received - from} bytes on reconnecting with 20 files of 50 KB open`);
  assert.ok(Object.values(app.buffers.store.get().all).every((b) => b.status === "ready" && b.text.length === 50_000));
});

test("Review reads the merge preview with the checks, not after them", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: true });
  await until(() => ready(app), 5000);
  const from = performance.now();
  const view = await mount(h(App.Provider, { value: app }, h(ReviewTool, {})));
  t.after(() => view.unmount());
  await until(() => link.sent.some((s) => s.at >= from && s.method === "vcs.mergePreview"), 5000);
  await link.quiet();
  // Before: the checks, then the preview and the checks again, in two round trips.
  // events.want, for the view's first listener of an event, goes with them.
  assert.deepEqual(link.since(from, ["events.want"]), { calls: 2, waves: 1 });
});

test("the phone's merge cards read the preview without its diffs", { timeout: 20000 }, async (t) => {
  const { host, link, app } = await slowWindow(t, { stored: true, px: 390 });
  host.merge = { ...host.merge, diff: "diff --git a/a.ts b/a.ts\n" + "+line\n".repeat(40_000), uncommitted: "diff --git a/b.ts b/b.ts\n" + "+line\n".repeat(40_000) };
  await until(() => ready(app), 5000);
  const from = performance.now();
  const before = link.received;
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/o" })));
  t.after(() => view.unmount());
  await until(() => link.sent.some((s) => s.at >= from && s.method === "vcs.mergePreview"), 5000);
  await new Promise((r) => setTimeout(r, 4 * oneWay));
  // Before, the card read both diffs for its counts: 560,545 bytes here.
  const bytes = link.received - before;
  assert.ok(bytes < 10_000, `${bytes} bytes for a merge card`);
});

test("the phone's Review reads its diffs several at a time", { timeout: 20000 }, async (t) => {
  const { link, app } = await slowWindow(t, { stored: true, changes: 20, px: 390 });
  await until(() => ready(app), 5000);
  const from = performance.now();
  const view = await mount(h(App.Provider, { value: app }, h(PhoneReview, { onOpen: () => {} })));
  t.after(() => view.unmount());
  const diffs = () => link.sent.filter((s) => s.at >= from && s.method === "vcs.diff");
  await until(() => diffs().length >= 20, 10000);
  await link.quiet();
  // Before, one after another: 20 round trips for 20 changed files.
  const waves = link.since(from, link.sent.filter((s) => s.method !== "vcs.diff").map((s) => s.method)).waves;
  assert.ok(waves <= 4, `${waves} round trips for 20 diffs`);
});

test("a stored project that was removed opens the first one without an error", { timeout: 20000 }, async (t) => {
  const { app, p, link } = await slowWindow(t, { stored: false });
  const said: string[] = [];
  const say = app.say.bind(app);
  app.say = (text: string) => (said.push(text), say(text));
  app.storage.setItem("flockdeck.project", "p-removed");
  await until(() => ready(app), 5000);
  await link.quiet();
  assert.equal(app.state.projectId, p.id);
  assert.deepEqual(said, []);
});

test("a stored project that is still listed says why its reads failed", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await slowWindow(t, { stored: true });
  const said: string[] = [];
  const say = app.say.bind(app);
  app.say = (text: string) => (said.push(text), say(text));
  host.files.delete(p.id); // listed, but its reads fail
  await until(() => said.length >= 2, 5000);
  assert.equal(app.state.projectId, p.id);
});

test("a file changed between its read and the watch starting is read again", { timeout: 20000 }, async (t) => {
  const { host, p, link, app } = await slowWindow(t, { stored: true });
  await until(() => ready(app), 5000);
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  await app.buffers.open(ref);
  const key = fileKey(ref);
  host.disconnect();
  await until(() => app.state.conn.status !== "connected", 5000);
  host.holding.add("files.watch");
  const reads = link.sent.filter((s) => s.method === "files.read").length;
  await until(() => app.state.conn.status === "connected", 5000);
  await until(() => host.calls.filter((c) => c.method === "files.read").length > reads, 5000);
  // Changed with no event, as the host's watch was not yet there to see it.
  host.files.get(p.id)!.set("a.ts", { text: "changed\n", version: 99 });
  host.release();
  await until(() => app.buffers.get(key)?.text === "changed\n", 5000);
});
