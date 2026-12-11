// The review's branch diff as the host lists it: each listed file with its
// own hunks, the agent's uncommitted work, and files too large to show.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { MergeState } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { BranchDiff } from "../src/review/Review.tsx";
import { mount, settled, until } from "./dom.ts";
import { ruleOf } from "./webfiles.ts";

async function branchDiff(t: { after: (f: () => unknown) => void }, merge: Partial<MergeState>, width?: number) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, ...merge };
  const app = new Controller(createClient(host.connect), memoryStorage(), width);
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  return { app, view };
}

test("each listed file shows its own hunks, whatever its name holds", { timeout: 20000 }, async (t) => {
  const { view } = await branchDiff(t, {
    // A folder name with " b/" in it, and a file that became a link, which git writes as two parts.
    diff: [
      "diff --git a/a b/c.txt b/a b/c.txt\n@@ -1 +1 @@\n-x\n+spaced\n",
      "diff --git a/l b/l\ndeleted file mode 100644\n@@ -1 +0,0 @@\n-file\n",
      "diff --git a/l b/l\nnew file mode 120000\n@@ -0,0 +1 @@\n+target\n",
      "diff --git a/z.txt b/z.txt\n@@ -1 +1 @@\n-1\n+zed\n",
    ].join(""),
    diffFiles: [
      { path: "a b/c.txt", rel: "a b/c.txt", added: 1, removed: 1 },
      { path: "l", rel: "l", added: 1, removed: 1 },
      { path: "z.txt", rel: "z.txt", added: 1, removed: 1 },
    ],
  });
  await until(() => view.root.querySelectorAll("section").length === 3);
  const [spaced, link, z] = [...view.root.querySelectorAll("section")].map((s) => s.textContent!);
  assert.match(spaced!, /^a b\/c\.txt.*spaced/);
  assert.match(link!, /^l.*file.*target/);
  assert.match(z!, /^z\.txt.*zed/);
});

test("why the uncommitted work is not shown spells out the characters of the setting it names", { timeout: 20000 }, async (t) => {
  const { view } = await branchDiff(t, { uncommittedHidden: "Work not committed yet is not shown: filter.a‮b.clean runs a program." });
  await until(() => view.root.textContent!.includes("Not committed yet"));
  assert.match(view.root.textContent!, /filter\.a\\u\{202e\}b\.clean/);
});

test("on the phone, a file too large to show has no Compare to open, which the phone does not have", { timeout: 20000 }, async (t) => {
  const { view } = await branchDiff(t, { diffFiles: [{ path: "big.txt", rel: "big.txt", added: 20000, removed: 0, cut: true }] }, 390);
  await until(() => view.root.textContent!.includes("Too large to show here."));
  assert.equal(
    [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Open it in Compare"),
    false,
  );
});

test("at 320px a file's counts stay on one line, and a cut file's note wraps", () => {
  assert.match(ruleOf("src/review/review.css", ".diff-file-stat"), /white-space: nowrap/);
  assert.match(ruleOf("src/review/review.css", ".review-cut"), /flex-wrap: wrap/);
});

test("with only uncommitted work, the diff says no commits differ yet, above that work", { timeout: 20000 }, async (t) => {
  const { view } = await branchDiff(t, { uncommitted: "diff --git a/w.txt b/w.txt\n@@ -1 +1 @@\n-old\n+in progress\n" });
  await until(() => view.root.textContent!.includes("Not committed yet"));
  assert.match(view.root.textContent!, /No commits differ from main yet\.Not committed yet/);
  assert.doesNotMatch(view.root.textContent!, /No differences/);
});
