// A file at a branch or commit beside the working copy.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App, useAppPick } from "../src/app/ctx.ts";
import { CompareRefTab } from "../src/compare/CompareRefTab.tsx";
import { FileAtTab } from "../src/compare/FileAtTab.tsx";
import { compare, refLabel, type AtRef, type Side } from "../src/compare/model.ts";
import { CommitTab, GitLogTab } from "../src/gitlog/GitLog.tsx";
import { branchOptions, fileHistoryItems } from "../src/gitlog/model.ts";
import { fileKey } from "../src/files/buffers.ts";
import { locationTab, type Tab } from "../src/app/layout.ts";
import { ExternalTab } from "../src/editor/ExternalTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const text = (t: string): Side => ({ kind: "text", text: t });
const missing: Side = { kind: "missing" };
const binary: Side = { kind: "binary" };
const at = (side: Side, path = "src/a.ts"): AtRef => ({ side, commit: "c".repeat(40), path });

test("how a file at a branch and the working copy compare", () => {
  assert.deepEqual(compare("src/a.ts", "main", at(text("1")), text("2")), { kind: "texts", left: "1", right: "2", notes: [] });
  assert.deepEqual(compare("src/a.ts", "main", at(text("1")), text("1")), { kind: "texts", left: "1", right: "1", notes: ["No differences."] });
  assert.deepEqual(compare("src/a.ts", "main", at(missing), text("2")), { kind: "texts", left: "", right: "2", notes: ["main has no a.ts."] });
  assert.deepEqual(compare("src/a.ts", "main", at(text("1")), missing), { kind: "texts", left: "1", right: "", notes: ["The working copy has no a.ts."] });
  assert.deepEqual(compare("src/a.ts", "main", at(text("1"), "src/old.ts"), text("2")), { kind: "texts", left: "1", right: "2", notes: ["On main it is src/old.ts."] });
  assert.deepEqual(compare("src/a.ts", "main", at(missing), missing), { kind: "note", note: "Neither main nor the working copy has a.ts." });
  const commit = "ab".repeat(20);
  assert.deepEqual(compare("src/a.ts", commit, at(binary), text("x")), { kind: "note", note: "a.ts is binary on commit abababab, so it cannot be compared as text." });
  assert.deepEqual(compare("src/a.ts", "main", at(text("x")), binary), { kind: "note", note: "a.ts is binary in the working copy, so it cannot be compared as text." });
  assert.deepEqual(compare("src/a.ts", "main", at(binary), binary), { kind: "note", note: "a.ts is binary on both sides, so it cannot be compared as text." });
  assert.equal(refLabel("feature/x"), "feature/x");
  assert.deepEqual(compare("src/a.ts", "main", at(text("1")), missing, "side"), { kind: "texts", left: "1", right: "", notes: ["Side has no a.ts."] });
  assert.deepEqual(compare("src/a.ts", "main", at(text("x")), binary, "side"), { kind: "note", note: "a.ts is binary on side, so it cannot be compared as text." });
});

test("a branch name with a hidden character is shown spelled out, and kept as it is to send", () => {
  const name = "main\u202e2.cod";
  assert.equal(refLabel(name), "main\\u{202e}2.cod");
  assert.deepEqual(branchOptions({ branches: [name] } as never, "Pick")[1], { value: name, label: "main\\u{202e}2.cod" });
});

test("every file menu has Compare with branch, which opens the comparison without a branch yet", () => {
  const opened: Tab[] = [];
  const items = fileHistoryItems((t) => opened.push(t), "", "src/a.ts");
  items.find((i) => i.label === "Compare with branch...")!.run();
  assert.deepEqual(opened, [{ kind: "compareRef", checkout: "", path: "src/a.ts" }]);
});

async function setup(t: { after(f: () => unknown): void }, files: Record<string, string> = { "a.ts": "now\n" }) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", files);
  host.branches = ["main", "side"];
  host.atRef.set("side", new Map([["a.ts", { text: "then\n" }]]));
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  // The tab as the layout holds it, as the editor area shows it.
  const Shown = () => {
    useAppPick("layout");
    const tab = app.activeTab();
    if (tab?.kind === "fileAt") return h(FileAtTab, { key: tab.ref, tab });
    return tab?.kind === "compareRef" ? h(CompareRefTab, { key: tab.ref ?? "", tab }) : null;
  };
  const view = await mount(h(App.Provider, { value: app }, h(Shown, {})));
  t.after(() => view.unmount());
  return { host, app, view, projectId: project.id, text: () => view.root.textContent ?? "" };
}

test("a file outside the checkout is compared at two commits by its path from the top, with no working copy read", { timeout: 20000 }, async (t) => {
  const { host, app, text } = await setup(t);
  const into = "a".repeat(40), branch = "b".repeat(40);
  host.atRef.set(into, new Map([["tools/gen.ts", { text: "old\n" }]]));
  host.atRef.set(branch, new Map([["tools/gen.ts", { text: "new\n" }]]));
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "tools/gen.ts", ref: into, topAt: branch }));
  await until(() => /Right: gen\.ts on commit bbbbbbbb\./.test(text()));
  const reads = host.calls.filter((c) => c.method === "vcs.fileAt").map((c) => c.params as { ref: string; top?: boolean });
  assert.deepEqual(reads.map((r) => [r.ref, r.top]).sort(), [[into, true], [branch, true]]);
  assert.ok(!host.calls.some((c) => c.method === "files.read"));
});

test("Compare with branch asks for a branch, then shows the file there beside the working copy", { timeout: 20000 }, async (t) => {
  const { app, view, text } = await setup(t);
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "a.ts" }));
  const select = () => view.root.querySelector<HTMLSelectElement>("select");
  await until(() => !!select());
  assert.ok(document.activeElement === select(), "the branch pick has the focus");
  assert.match(text(), /Pick a branch to compare a\.ts with/);
  assert.equal(view.root.querySelector("label")?.textContent, "Compare a.ts with");
  select()!.value = "side";
  await settled(() => select()!.dispatchEvent(new Event("input", { bubbles: true })));
  assert.deepEqual(app.activeTab(), { kind: "compareRef", checkout: "", path: "a.ts", ref: "side" });
  await until(() => !!view.root.querySelector(".cm-mergeView"));
  assert.match(text(), /Left: a\.ts on side\. Right: the working copy\./);
  // The focus stays on the pick, so the result is said.
  assert.equal(view.root.querySelector("[role=status]")?.textContent, "Left: a.ts on side. Right: the working copy.");
  const sides = [...view.root.querySelectorAll(".cm-content")].map((c) => c.textContent);
  assert.deepEqual(sides, ["then", "now"]);
  assert.deepEqual(
    [...view.root.querySelectorAll(".cm-content")].map((c) => c.getAttribute("aria-label")),
    ["a.ts on side", "The working copy"],
  );
});

test("a branch's side is read again when a commit moves the branch", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "a.ts", ref: "side" }));
  const sides = () => [...view.root.querySelectorAll(".cm-content")].map((c) => c.textContent);
  await until(() => sides()[0] === "then");
  host.atRef.set("side", new Map([["a.ts", { text: "later\n" }]]));
  host.emit("vcs.changed", { projectId, checkout: "" });
  await until(() => sides()[0] === "later");
});

test("the working copy side is the editor's text when it has unsaved changes", { timeout: 20000 }, async (t) => {
  const { app, view, text } = await setup(t);
  const ref = app.fileRef({ path: "a.ts", checkout: "" });
  await app.buffers.open(ref);
  await settled(() => app.buffers.replace(fileKey(ref), "typed\n"));
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "a.ts", ref: "side" }));
  await until(() => !!view.root.querySelector(".cm-mergeView"));
  assert.match(text(), /Right: the working copy, with unsaved changes\./);
  assert.equal(view.root.querySelectorAll(".cm-content")[1]?.textContent, "typed");
});

test("a file the branch lacks, a binary file and an unknown ref are said", { timeout: 20000 }, async (t) => {
  const { host, app, view, text } = await setup(t, { "a.ts": "now\n", "new.ts": "fresh\n", "pic.png": "\u0000png" });
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "new.ts", ref: "side" }));
  await until(() => text().includes("side has no new.ts."));
  assert.ok(view.root.querySelector(".cm-mergeView"), "what the working copy has is still shown");
  host.atRef.get("side")!.set("pic.png", { text: "\u0000old" });
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "pic.png", ref: "side" }));
  await until(() => text().includes("pic.png is binary on both sides"));
  await settled(() => app.open({ kind: "compareRef", checkout: "", path: "a.ts", ref: "gone" }));
  await until(() => text().includes("Cannot compare a.ts"));
  assert.match(text(), /No commit called gone/);
});

test("a commit's file opens at the commit beside the working copy", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t);
  const id = "1".repeat(40);
  host.commits = [{ id, parents: [], author: "Ada", email: "a@x", date: "2026-03-01T10:00:00Z", subject: "One" }];
  host.commitFiles.set(id, [{ path: "a.ts", status: "M" }]);
  const view = await mount(h(App.Provider, { value: app }, h(CommitTab, { tab: { kind: "commit", checkout: "", commit: id } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent?.includes("Compare with working copy") ?? false);
  const compareButton = button(view.root, "Compare with working copy");
  assert.equal(compareButton.getAttribute("aria-label"), "Compare a.ts at 11111111 with the working copy");
  await settled(() => compareButton.click());
  assert.deepEqual(app.activeTab(), { kind: "compareRef", path: "a.ts", checkout: "", ref: id });
});

test("a file's log shows the file as a commit had it, read only, under its name then", { timeout: 20000 }, async (t) => {
  const { host, app, view, text, projectId } = await setup(t);
  app.store.set({ projectId, checkout: "" });
  const id = "2".repeat(40);
  host.commits = [{ id, parents: [], author: "Ada", email: "a@x", date: "2026-03-01T10:00:00Z", subject: "One" }];
  host.atRef.set(id, new Map([["a.ts", { text: "long ago\n", from: "old.ts" }]]));
  host.commitFiles.set(id, [{ path: "a.ts", status: "M" }]);
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "", path: "a.ts" } })));
  t.after(() => log.unmount());
  await until(() => !!log.root.querySelector(".change"));
  await settled(() => log.root.querySelector(".change")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  const item = [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent === "Show the file at this commit")!;
  await settled(() => item.click());
  assert.deepEqual(app.activeTab(), { kind: "fileAt", path: "a.ts", checkout: "", ref: id });
  await until(() => !!view.root.querySelector(".cm-content"));
  const content = view.root.querySelector(".cm-content")!;
  assert.equal(content.textContent, "long ago");
  assert.equal(content.getAttribute("aria-label"), "a.ts at commit 22222222");
  assert.match(text(), /It was named old\.ts then\./);
});

test("a definition outside the project opens read only at its line, and a file no server named is refused", { timeout: 20000 }, async (t) => {
  const range = { start: { line: 2, character: 5 }, end: { line: 2, character: 12 } };
  assert.deepEqual(locationTab({ path: "src/a.ts", external: false, range }, "/w"), { kind: "file", path: "src/a.ts", checkout: "/w", line: 3, col: 6 });
  const tab = locationTab({ path: "C:\\Go\\src\\fmt\\print.go", external: true, range }, "/w");
  assert.deepEqual(tab, { kind: "external", path: "C:\\Go\\src\\fmt\\print.go", line: 3, col: 6 });
  assert.ok(tab.kind === "external");

  const { host, app } = await setup(t);
  host.external.set(tab.path, "package fmt\n\nfunc Println() {}\n");
  const view = await mount(h(App.Provider, { value: app }, h(ExternalTab, { tab })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-content"));
  assert.match(view.root.textContent!, /C:\\Go\\src\\fmt\\print\.go, outside the project, read only\./);
  assert.equal(view.root.querySelector(".cm-content")!.getAttribute("aria-label"), "print.go");
  assert.equal(view.root.querySelector(".cm-content")!.getAttribute("aria-readonly"), "true");

  const refused = await mount(h(App.Provider, { value: app }, h(ExternalTab, { tab: { kind: "external", path: "/etc/passwd" } })));
  t.after(() => refused.unmount());
  await until(() => refused.root.textContent!.includes("Cannot show passwd"));
  assert.match(refused.root.textContent!, /Only a file a language server pointed to can be shown/);
});
