// Two worktrees newly predicted to conflict are told as it happens, while
// both can still change course: once, and not for the forecast first read.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { WorktreeList } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { newClashes } from "../src/trees/forecast.ts";
import { newClashText } from "../src/trees/clashnotice.ts";
import { until } from "./dom.ts";

const trees = [
  { path: "/o", branch: "main", main: true },
  { path: "/w/flag", branch: "fix-flag" },
  { path: "/w/cache", branch: "add-cache" },
  { path: "/w/docs", branch: "docs" },
];
const overlap = (a: string, b: string, conflicts?: string[]) => ({ a, b, files: conflicts ?? ["x.go"], ...(conflicts && { conflicts }) });
const listOf = (...overlaps: WorktreeList["overlaps"]): WorktreeList => ({ worktrees: trees, overlaps, order: [] });

test("a clash is new when the pair was not predicted to conflict before", () => {
  const before = listOf(overlap("/w/flag", "/w/docs"), overlap("/w/docs", "/w/cache", ["README.md"]));
  const after = listOf(overlap("/w/flag", "/w/cache", ["api/server.go"]), overlap("/w/cache", "/w/docs", ["README.md"]), overlap("/w/flag", "/w/docs", ["main.go"]));
  assert.deepEqual(
    newClashes(before, after).map((o) => [o.a, o.b]),
    [["/w/flag", "/w/cache"], ["/w/flag", "/w/docs"]],
  );
  assert.deepEqual(newClashes(undefined, after), [], "the first read tells nothing");
  assert.equal(newClashText(after, newClashes(before, after).slice(0, 1)), "fix-flag and add-cache are now predicted to conflict in api/server.go. Merging one first and rebasing the other keeps them apart.");
  assert.equal(
    newClashText(after, newClashes(before, after)),
    "fix-flag and add-cache are now predicted to conflict in api/server.go, and fix-flag and docs in main.go. Merging one first and rebasing the other keeps them apart.",
  );
});

test("a clash with the project folder's branch, as after another worktree merges into it, says to rebase onto it", () => {
  const before = listOf();
  const after = listOf(overlap("/o", "/w/flag", ["api/server.go"]));
  assert.equal(newClashText(after, newClashes(before, after)), "main and fix-flag are now predicted to conflict in api/server.go. Rebase fix-flag onto main to resolve them in its worktree, before it merges.");
  const both = listOf(overlap("/o", "/w/flag", ["a.go"]), overlap("/w/cache", "/o", ["b.go"]));
  assert.match(newClashText(both, newClashes(before, both)), /\. Rebase each worktree onto main to resolve them in its own worktree, before it merges\.$/);
});

test("the window tells a new clash once, with Worktrees", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  host.worktrees = trees;
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  await app.forecast.load(p.id);
  assert.equal(app.state.toast, undefined);
  host.overlaps = [overlap("/w/flag", "/w/cache", ["api/server.go"])];
  await app.forecast.load(p.id);
  await until(() => app.state.toast !== undefined);
  assert.match(app.state.toast!.text, /^fix-flag and add-cache are now predicted to conflict in api\/server\.go\./);
  assert.equal(app.state.toast!.action?.label, "Worktrees");
  app.state.toast!.action!.run();
  assert.ok(app.activeTab()?.kind === "trees");
  app.store.set({ toast: undefined });
  await app.forecast.load(p.id);
  assert.equal(app.state.toast, undefined, "told once");
});
