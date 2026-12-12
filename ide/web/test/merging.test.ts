import { test } from "node:test";
import assert from "node:assert/strict";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { conflictWarning, regionsTitle, reviewTitle, selfMerge } from "../src/review/model.ts";
import type { MergeState } from "../../proto/ts/proto.ts";

const state = (patch: Partial<MergeState>) => ({ branch: "side", into: "main", ...patch }) as MergeState;
const settle = () => new Promise((r) => setTimeout(r, 20));

test("a merge that git cannot make is said before it is asked for", () => {
  assert.equal(conflictWarning(state({})), undefined);
  assert.equal(conflictWarning(state({ conflicts: ["schema.sql"] })), "Will conflict with main in schema.sql");
  assert.equal(conflictWarning(state({ conflicts: ["a", "b", "c", "d"] })), "Will conflict with main in a, b, c and 1 more");
});

test("the project's own checkout has no merge, and review tabs are told apart", () => {
  assert.equal(selfMerge(state({ branch: "main" })), true);
  assert.equal(selfMerge(state({})), false);
  assert.equal(reviewTitle(""), "Review");
  assert.equal(reviewTitle("C:\\work\\fix-login"), "Review: fix-login");
});

test("a merge under way fills in git's message, once, so Commit is ready", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect, { backoff: [0.01] }));
  await settle();
  app.store.set({ projectId: "p", checkout: "" });
  host.merging = "Merge branch 'feat-a' into main";
  await app.refreshStatus();
  assert.equal(app.state.commitMessage, "Merge branch 'feat-a' into main");
  // Cleared by hand while the same merge goes on, it stays cleared.
  app.store.set({ commitMessage: "" });
  await app.refreshStatus();
  assert.equal(app.state.commitMessage, "");
  // A message already written is not replaced.
  host.merging = undefined;
  await app.refreshStatus();
  app.store.set({ commitMessage: "my words" });
  host.merging = "Merge branch 'feat-b' into main";
  await app.refreshStatus();
  assert.equal(app.state.commitMessage, "my words");
  app.dispose();
  app.transport.close();
});

test("a merge resolved to our side, with nothing changed, can be committed", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect, { backoff: [0.01] }));
  await settle();
  app.store.set({ projectId: "p", checkout: "", commitMessage: "merge side", status: { ...(app.state.status as object), changes: [], merging: true } as never });
  const sent: string[] = [];
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: string, p: never) => (sent.push(m), call(m as never, p))) as typeof app.transport.call;
  await app.commit([]);
  assert.ok(sent.includes("vcs.commit"));
  app.dispose();
  app.transport.close();
});

test("a merge preview lists where it would conflict, with what each branch has there", async (t) => {
  const regions = [
    { path: "ten.txt", line: 3, ours: "three on main\n", theirs: "three on the side\n" },
    { path: "ten.txt", line: 8, ours: "eight on main\n", theirs: "" },
    { path: "b.txt", line: 1, ours: "b\n", theirs: "B\n" },
  ];
  assert.equal(regionsTitle(state({ regions })), "Where it conflicts: 3 regions in 2 files");
  assert.equal(regionsTitle(state({ regions: regions.slice(0, 1) })), "Where it conflicts: 1 region");

  const { mount, window } = await import("./dom.ts");
  const { h } = await import("preact");
  const { ConflictRegions } = await import("../src/review/merge/Regions.tsx");
  const view = await mount(h(ConflictRegions, { merge: state({ regions }) }));
  t.after(async () => {
    await view.unmount();
    window.happyDOM.close();
  });
  const shown = [...view.root.querySelectorAll(".conflict-region")].map((e) => e.textContent);
  assert.deepEqual(shown, [
    "ten.txt, line 3main hasthree on main\nside hasthree on the side\n",
    "ten.txt, line 8main haseight on main\nside has(nothing)",
    "b.txt, line 1main hasb\nside hasB\n",
  ]);
  const empty = await mount(h(ConflictRegions, { merge: state({}) }));
  assert.equal(empty.root.textContent, "");
  await empty.unmount();
});

test("a conflict region's text shows its control and bidi characters spelled out", async (t) => {
  const { mount, window } = await import("./dom.ts");
  const { h } = await import("preact");
  const { ConflictRegions } = await import("../src/review/merge/Regions.tsx");
  const regions = [{ path: "a.ts", line: 1, ours: "ok \u202Ereversed\n", theirs: "bell\u0007\n" }];
  const view = await mount(h(ConflictRegions, { merge: state({ regions }) }));
  t.after(async () => {
    await view.unmount();
    window.happyDOM.close();
  });
  const pres = [...view.root.querySelectorAll(".conflict-region pre")].map((p) => p.textContent);
  assert.deepEqual(pres, ["ok \\u{202e}reversed\n", "bell\\u{7}\n"]);
});

test("with no conflict left, the merge under way has Commit merge, which commits it with git's message", async (t) => {
  const { mount, settled, until, window, button } = await import("./dom.ts");
  const { h } = await import("preact");
  const { App } = await import("../src/app/ctx.ts");
  const { OperationCard } = await import("../src/changes/OperationCard.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "a" });
  host.changes.set(p.id, [{ path: "a.ts", index: "M", worktree: " ", conflict: false }]);
  host.merging = "Merge branch 'side' into main";
  const app = deskController(createClient(host.connect, { backoff: [0.01] }));
  t.after(() => (app.dispose(), app.transport.close()));
  await settle();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  app.store.set({ commitMessage: "" });
  const base = { projectId: p.id, checkout: "" };
  const card = (conflicts: string[]) => mount(h(App.Provider, { value: app }, h(OperationCard, { op: "merge", branch: "main", base, conflicts })));
  const stuck = await card(["b.ts"]);
  t.after(() => stuck.unmount());
  assert.ok(![...stuck.root.querySelectorAll("button")].some((b) => b.textContent === "Commit merge"), "not while a file conflicts");
  const ready = await card([]);
  t.after(async () => {
    await ready.unmount();
    window.happyDOM.close();
  });
  await settled(() => button(ready.root, "Commit merge").click());
  await until(() => host.calls.some((c) => c.method === "vcs.commit"));
  const sent = host.calls.find((c) => c.method === "vcs.commit")!.params as { paths: string[]; message: string };
  assert.deepEqual([sent.paths, sent.message], [["a.ts"], "Merge branch 'side' into main"]);
  await until(() => (app.state.toast as { text?: string } | undefined)?.text === "The merge is committed.");
});
