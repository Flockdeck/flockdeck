// The phone's Compare: a file as a branch or commit has it against the
// working copy, as one column of lines, reached from the file and from a
// branch diff's file too large to show.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { File } from "../src/phone/files/File.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { button, mount, settled, until } from "./dom.ts";
import { ruleOf } from "./webfiles.ts";

const pick = async (root: Element, value: string) => {
  const select = root.querySelector<HTMLSelectElement>("select")!;
  select.value = value;
  await settled(() => select.dispatchEvent(new Event("input", { bubbles: true })));
};

test("Compare with branch on the phone shows the file there against the working copy in one column", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a‮.ts": "now\n" });
  host.branches.push("side");
  host.atRef.set("side", new Map([["a‮.ts", { text: "then\n" }]]));
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(File, { path: "a‮.ts", onOpenFile: () => {} })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Compare with branch..."));
  await settled(() => button(view.root, "Compare with branch...").click());
  await until(() => [...view.root.querySelectorAll("option")].some((o) => o.value === "side"));
  assert.equal(view.root.querySelector("label")?.textContent, "Compare a\\u{202e}.ts with");
  await pick(view.root, "side");
  await until(() => !!view.root.querySelector(".cm-deletedChunk"));
  assert.equal(view.root.querySelector(".cm-mergeView"), null, "not side by side");
  assert.equal(view.root.querySelectorAll(".cm-editor").length, 1);
  assert.match(ruleOf("src/styles/shell.css", ".editor-unified .cm-deletedChunk .cm-deletedLine"), /line-through/);
  assert.match(view.root.querySelector(".cm-deletedChunk")!.textContent!, /then/);
  assert.match(view.root.textContent!, /Struck-through lines are a\\u\{202e\}\.ts on side; the rest is the working copy\./);
  assert.ok(host.calls.some((c) => c.method === "vcs.fileAt" && c.params.ref === "side"));
  // Back returns to the file.
  await settled(() => button(view.root, "Back to the file").click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Compare with branch..."));
});

test("a branch diff's file too large to show opens in the phone's Compare, and Back returns to the diff", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 });
  host.merge = { ...host.merge, diffFiles: [{ path: "big.txt", rel: "big.txt", added: 20000, removed: 0, cut: true }] };
  host.atRef.set(host.merge.intoCommit, new Map([["big.txt", { text: "old\n" }]]));
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Show the diff"));
  await settled(() => button(view.root, "Show the diff").click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Open it in Compare"));
  await settled(() => button(view.root, "Open it in Compare").click());
  await until(() => host.calls.some((c) => c.method === "vcs.fileAt" && c.params.ref === host.merge.intoCommit && c.params.checkout === "/o-wt/moves"));
  await until(() => !!view.root.querySelector(".cm-editor"));
  await settled(() => button(view.root, "Back to the diff").click());
  await until(() => view.root.textContent!.includes("Too large to show here."));
});
