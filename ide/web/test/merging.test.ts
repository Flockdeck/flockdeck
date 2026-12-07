import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { conflictWarning, reviewTitle, selfMerge } from "../src/review/model.ts";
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
  assert.equal(reviewTitle(""), "Branch diff");
  assert.equal(reviewTitle("C:\\work\\fix-login"), "fix-login diff");
});

test("a merge under way fills in git's message, once, so Commit is ready", async () => {
  const host = new FakeHost();
  const app = new Controller(createClient(host.connect, { backoff: [0.01] }));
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
  const app = new Controller(createClient(host.connect, { backoff: [0.01] }));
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
