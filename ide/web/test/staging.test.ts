import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Controller } from "../src/app/controller.ts";
import { canUnstage } from "../src/changes/diff.ts";

const settle = (ms = 20) => new Promise<void>((r) => setTimeout(r, ms));

test("Unstage is offered for a staged change that Revert would discard", () => {
  const change = (index: string, worktree: string, conflict = false) => ({ path: "a", index, worktree, conflict });
  assert.equal(canUnstage(change("M", ".")), true);
  assert.equal(canUnstage(change("M", "M")), true);
  assert.equal(canUnstage(change("D", ".")), true);
  assert.equal(canUnstage(change(".", "M")), false, "nothing staged");
  assert.equal(canUnstage(change("?", "?")), false, "untracked");
  assert.equal(canUnstage(change("A", ".")), false, "Revert already unstages it");
  assert.equal(canUnstage(change("U", "U", true)), false, "a conflict is resolved, not unstaged");
});

test("unstaging asks the host for the change's paths and reads the status again", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const t = createClient(host.connect, { backoff: [0.01] });
  const app = new Controller(t);
  await settle();
  host.changes.set(p.id, [{ path: "a.txt", index: "M", worktree: "M", conflict: false }]);
  await app.refreshStatus();
  const [c] = typeof app.state.status === "object" ? app.state.status.changes : [];
  await app.unstage(c!);
  const call = host.calls.find((x) => x.method === "vcs.unstage");
  assert.deepEqual((call?.params as { paths: string[] }).paths, ["a.txt"]);
  const after = typeof app.state.status === "object" ? app.state.status.changes : [];
  assert.equal(after[0]?.index, ".");
  assert.equal(app.state.gitError, undefined);
  app.dispose();
  t.close();
});
