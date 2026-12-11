// Comparing two files, a file with the clipboard, and two folders, and the
// history of a file's lines.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorState } from "@codemirror/state";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App, useAppPick } from "../src/app/ctx.ts";
import { ContextMenus } from "../src/app/contextmenu.tsx";
import { tabId as tabIdOf, type Tab } from "../src/app/layout.ts";
import { CompareFilesTab } from "../src/compare/CompareFilesTab.tsx";
import { CompareFoldersTab } from "../src/compare/CompareFoldersTab.tsx";
import { byFolder, compareTwo, compareWithClipboard, folderEntryTab, readClipboard, type Side } from "../src/compare/model.ts";
import { selectedLines } from "../src/editor/lines.ts";
import { FileTree } from "../src/files/Tree.tsx";
import { LineHistoryTab } from "../src/gitlog/LineHistory.tsx";
import { lineHistoryItem, lineHistoryNote } from "../src/gitlog/model.ts";
import { EditorView } from "@codemirror/view";
import { fileKey } from "../src/files/buffers.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MaxFileSize } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const text = (t: string): Side => ({ kind: "text", text: t });

test("how two files compare, and what is said when they cannot be", () => {
  assert.deepEqual(compareTwo({ name: "a", side: text("1") }, { name: "b", side: text("2") }), { kind: "texts", left: "1", right: "2", notes: [] });
  assert.deepEqual(compareTwo({ name: "a", side: text("1") }, { name: "b", side: text("1") }), { kind: "texts", left: "1", right: "1", notes: ["No differences."] });
  assert.deepEqual(compareTwo({ name: "a", side: { kind: "missing" } }, { name: "b", side: text("2") }), { kind: "texts", left: "", right: "2", notes: ["a is not there now."] });
  assert.deepEqual(compareTwo({ name: "a", side: { kind: "missing" } }, { name: "b", side: { kind: "missing" } }), { kind: "note", note: "Neither a nor b is there now." });
  assert.deepEqual(compareTwo({ name: "a", side: { kind: "binary" } }, { name: "b", side: text("2") }), { kind: "note", note: "a is not text, so they cannot be compared." });
});

test("the clipboard is refused when it cannot be read, or holds more than a file may", async () => {
  await assert.rejects(readClipboard(() => Promise.reject(new Error("denied"))), /cannot be read here/);
  await assert.rejects(readClipboard(async () => "x".repeat(MaxFileSize + 1)), /more than 5 MB/);
  assert.equal(await readClipboard(async () => "ok"), "ok");
});

test("the lines a selection covers, leaving out a line it only reaches the start of", () => {
  const doc = "one\ntwo\nthree\nfour\n";
  const at = (anchor: number, head: number) => selectedLines(EditorState.create({ doc, selection: { anchor, head } }));
  assert.deepEqual(at(5, 5), { start: 2, end: 2 }, "a caret is its line");
  assert.deepEqual(at(0, 8), { start: 1, end: 2 }, "whole lines 1 and 2");
  assert.deepEqual(at(5, 10), { start: 2, end: 3 });
  const opened: Tab[] = [];
  const item = lineHistoryItem((t) => opened.push(t), "", "a.go", 2, 3);
  assert.equal(item.label, "Show history for lines 2-3");
  item.run();
  assert.deepEqual(opened, [{ kind: "lineHistory", checkout: "", path: "a.go", start: 2, end: 3 }]);
  const unsaved = lineHistoryItem(() => {}, "", "a.go", 2, 3, true);
  assert.deepEqual([unsaved.disabled, unsaved.hint], [true, "Save first"], "the host counts the lines as saved");
});

test("a line history says where the last commit has the lines, and which have no history", () => {
  const asked = { path: "src/a.go", start: 4, end: 6 };
  assert.equal(lineHistoryNote(asked, { start: 4, end: 6, commits: [] }), "The commits that changed lines 4-6 of a.go, newest first: 0 commits.");
  assert.equal(
    lineHistoryNote(asked, { start: 2, end: 3, uncommitted: 1, commits: [] }),
    "The commits that changed lines 4-6 of a.go, newest first: 0 commits. The last commit has them as lines 2-3. 1 of the lines is not committed, and has no history.",
  );
  assert.match(lineHistoryNote(asked, { start: 4, end: 6, renamedFrom: "src/old.go", commits: [] }), /The last commit has the file as src\/old\.go; the rename is not committed\./);
});

test("a folder comparison's files, by folder, each opening beside its namesake or alone", () => {
  const entries = [
    { path: "z.txt", state: "added" as const },
    { path: "lib/b.ts", state: "changed" as const },
    { path: "lib/c.ts", state: "removed" as const },
  ];
  assert.deepEqual(
    byFolder(entries).map((g) => [g.dir, g.entries.map((e) => e.path)]),
    [
      ["", ["z.txt"]],
      ["lib", ["lib/b.ts", "lib/c.ts"]],
    ],
  );
  const tab = { checkout: "", path: "old", with: "new" };
  assert.deepEqual(folderEntryTab(tab, entries[1]!), { kind: "compareFiles", checkout: "", path: "old/lib/b.ts", with: "new/lib/b.ts" });
  assert.deepEqual(folderEntryTab(tab, entries[0]!), { kind: "file", checkout: "", path: "new/z.txt" });
  assert.deepEqual(folderEntryTab(tab, entries[2]!), { kind: "file", checkout: "", path: "old/lib/c.ts" });
});

async function setup(t: { after(f: () => unknown): void }, files: Record<string, string>, withTree = false) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  // The tab as the layout holds it, as the editor area shows it.
  const Shown = () => {
    useAppPick("layout");
    const tab = app.activeTab();
    if (tab?.kind === "compareFiles") return h(CompareFilesTab, { tab });
    if (tab?.kind === "compareFolders") return h(CompareFoldersTab, { tab });
    if (tab?.kind === "lineHistory") return h(LineHistoryTab, { tab });
    return null;
  };
  const view = await mount(h(App.Provider, { value: app }, [withTree ? h(FileTree, {}) : null, h(ContextMenus, null), h("main", null, h(Shown, {}))]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  return { host, app, view, shown: () => view.root.querySelector("main")!.textContent ?? "" };
}

async function choose(root: HTMLElement, name: string, item: string) {
  const find = () => [...root.querySelectorAll<HTMLElement>("[role=treeitem]")].find((x) => x.querySelector(".tree-name")?.textContent?.startsWith(name));
  await until(() => !!find());
  find()!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2, clientX: 40, clientY: 30 }));
  await settled();
  const found = [...root.querySelectorAll<HTMLButtonElement>("[role=menu] [role=menuitem]")].find((b) => b.querySelector("span")?.textContent === item);
  assert.ok(found, `no ${item} in the menu`);
  await settled(() => found.click());
}

test("the tree compares a file picked for compare with another, side by side", { timeout: 20000 }, async (t) => {
  const { app, view, shown } = await setup(t, { "a.txt": "one\n", "b.txt": "two\n" }, true);
  await choose(view.root, "a.txt", "Select for compare");
  await choose(view.root, "b.txt", "Compare with a.txt");
  assert.deepEqual(app.activeTab(), { kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" });
  await until(() => !!view.root.querySelector(".cm-mergeView"));
  assert.match(shown(), /Left: a\.txt\. Right: b\.txt, read only\./);
  assert.deepEqual(
    [...view.root.querySelectorAll(".cm-content")].map((c) => c.textContent),
    ["one", "two"],
  );
});

test("a file beside the clipboard's text, kept only while the window is open", { timeout: 20000 }, async (t) => {
  const { app, view, shown } = await setup(t, { "a.txt": "one\n" });
  await settled(() => compareWithClipboard((tab) => app.open(tab), "", "a.txt", async () => "pasted\n"));
  await until(() => !!view.root.querySelector(".cm-mergeView"));
  assert.match(shown(), /Right: the clipboard, read only\./);
  assert.deepEqual(
    [...view.root.querySelectorAll(".cm-content")].map((c) => c.textContent),
    ["one", "pasted"],
  );
  await settled(() => app.open({ kind: "compareFiles", checkout: "", path: "b.txt", with: "" }));
  assert.match(shown(), /kept only while the window is open/);
});

test("two folders compare file by file, and a changed file opens beside its namesake", { timeout: 20000 }, async (t) => {
  const { host, app, view, shown } = await setup(t, { "old/a.txt": "1\n", "old/same.txt": "s\n", "old/gone.txt": "g\n", "new/a.txt": "2\n", "new/same.txt": "s\n", "new/lib/n.txt": "n\n" }, true);
  await choose(view.root, "old", "Select for compare");
  await choose(view.root, "new", "Compare with old");
  assert.deepEqual(app.activeTab(), { kind: "compareFolders", checkout: "", path: "old", with: "new" });
  await until(() => shown().includes("differ"));
  assert.match(shown(), /new against old: 3 files differ\./);
  assert.deepEqual(host.calls.filter((c) => c.method === "files.compareFolders").map((c) => [c.params.path, c.params.to]), [["old", "new"]]);
  const links = [...view.root.querySelectorAll<HTMLButtonElement>(".compare-entry")];
  assert.deepEqual(
    links.map((a) => a.textContent),
    ["a.txt Changed", "gone.txt Removed", "n.txt Added"],
  );
  // One Tab stop for the list; Down moves to the next file.
  assert.deepEqual(links.map((a) => a.tabIndex), [0, -1, -1]);
  links[0]!.focus();
  links[0]!.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  assert.equal(document.activeElement, links[1]);
  await settled(() => links[0]!.click());
  assert.deepEqual(app.activeTab(), { kind: "compareFiles", checkout: "", path: "old/a.txt", with: "new/a.txt" });
});

test("the history of some lines lists each commit with its diff of them", { timeout: 20000 }, async (t) => {
  const { host, app, view, shown } = await setup(t, { "a.go": "package a\n" });
  host.lineLogs.set("a.go", {
    commits: [
      {
        id: "c".repeat(40),
        parents: [],
        author: "Ada",
        email: "",
        date: "2026-12-01T10:00:00Z",
        subject: "Rename the field",
        diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -2,1 +2,1 @@\n-old line\n+new line",
      },
    ],
  });
  await settled(() => app.open({ kind: "lineHistory", checkout: "", path: "a.go", start: 2, end: 2 }));
  await until(() => shown().includes("Rename the field"));
  assert.deepEqual(host.lineLogAsked, { start: 2, end: 2 });
  assert.match(shown(), /The commits that changed line 2 of a\.go, newest first: 1 commit\./);
  assert.deepEqual(
    [...view.root.querySelectorAll(".diff-row .diff-text")].map((x) => x.textContent),
    ["old line", "new line"],
  );
});

const sides = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>(".cm-editor")];

test("the left file of a comparison is changed and saved there, the right stays read only", { timeout: 20000 }, async (t) => {
  const { host, app, view, shown } = await setup(t, { "a.txt": "one\n", "b.txt": "two\n" });
  await settled(() => app.open({ kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" }));
  await until(() => sides(view.root).length === 2);
  const [left, right] = sides(view.root).map((e) => EditorView.findFromDOM(e)!);
  assert.equal(right!.state.readOnly, true);
  assert.equal(left!.state.readOnly, false);
  await settled(() => left!.dispatch({ changes: { from: 0, insert: "zero\n" } }));
  const key = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  assert.equal(app.buffers.get(key)?.text, "zero\none\n");
  assert.match(shown(), /Left: a\.txt, with unsaved changes\./);
  const save = [...view.root.querySelectorAll<HTMLButtonElement>("main button")].find((b) => b.textContent === "Save")!;
  await settled(() => save.click());
  await until(() => host.files.get(app.state.projectId!)!.get("a.txt")?.text === "zero\none\n");
  assert.doesNotMatch(shown(), /unsaved/);
});

test("a comparison's file stays held while its file tab is open, and closing the last asks about unsaved text", { timeout: 20000 }, async (t) => {
  const { app, view } = await setup(t, { "a.txt": "one\n", "b.txt": "two\n" });
  const key = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  const compare: Tab = { kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" };
  await settled(() => app.open({ kind: "file", checkout: "", path: "a.txt" }));
  await settled(() => app.open(compare));
  await until(() => sides(view.root).length === 2);
  await settled(() => EditorView.findFromDOM(sides(view.root)[0]!)!.dispatch({ changes: { from: 0, insert: "x" } }));
  await settled(() => app.close("file::a.txt"));
  assert.equal(app.state.dialog, undefined, "the comparison still shows the text");
  assert.equal(app.buffers.get(key)?.text, "xone\n");
  await settled(() => app.close(tabIdOf(compare)));
  assert.equal((app.state.dialog as { kind: string } | undefined)?.kind, "unsaved");
});

test("lines that are only uncommitted are said to have no history", { timeout: 20000 }, async (t) => {
  const { host, app, shown } = await setup(t, { "a.go": "package a\n" });
  host.lineLogs.set("a.go", { uncommitted: 2, commits: [] });
  await settled(() => app.open({ kind: "lineHistory", checkout: "", path: "a.go", start: 1, end: 2 }));
  await until(() => shown().includes("not committed"));
  assert.equal(shown(), "Lines 1-2 of a.go are not committed yet, so there is no history to show.");
});

test("a CRLF file opened in a comparison stays clean, and typing keeps its endings", { timeout: 20000 }, async (t) => {
  const { app, view } = await setup(t, { "a.txt": "one\r\ntwo\r\n", "b.txt": "two\r\n" });
  await settled(() => app.open({ kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" }));
  await until(() => sides(view.root).length === 2);
  const key = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  const b = () => app.buffers.get(key)!;
  assert.equal(b().text, b().saved, "opening it changed nothing");
  await settled(() => EditorView.findFromDOM(sides(view.root)[0]!)!.dispatch({ changes: { from: 0, insert: "Z" } }));
  assert.equal(b().text, "Zone\r\ntwo\r\n");
});

test("a comparison asks which to keep when its file changes on disk under unsaved text", { timeout: 20000 }, async (t) => {
  const { host, app, view, shown } = await setup(t, { "a.txt": "one\n", "b.txt": "two\n" });
  await settled(() => app.open({ kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" }));
  await until(() => sides(view.root).length === 2);
  const key = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  await settled(() => EditorView.findFromDOM(sides(view.root)[0]!)!.dispatch({ changes: { from: 0, insert: "mine " } }));
  host.touch(app.state.projectId!, "a.txt", "theirs\n");
  await settled(() => app.buffers.changedOnDisk(key));
  assert.match(shown(), /The file changed while you had unsaved edits\./);
});

test("closing a clipboard comparison lets its text go", { timeout: 20000 }, async (t) => {
  const { app, view, shown } = await setup(t, { "a.txt": "one\n" });
  await settled(() => compareWithClipboard((tab) => app.open(tab), "", "a.txt", async () => "pasted\n"));
  await until(() => !!view.root.querySelector(".cm-mergeView"));
  const tab: Tab = { kind: "compareFiles", checkout: "", path: "a.txt", with: "" };
  await settled(() => app.close(tabIdOf(tab)));
  await settled(() => app.open(tab));
  assert.match(shown(), /kept only while the window is open/);
});

test("when the right file goes, unsaved text on the left stays open in its own tab", { timeout: 20000 }, async (t) => {
  const { app, view } = await setup(t, { "a.txt": "one\n", "b.txt": "two\n" });
  await settled(() => app.open({ kind: "compareFiles", checkout: "", path: "a.txt", with: "b.txt" }));
  await until(() => sides(view.root).length === 2);
  await settled(() => EditorView.findFromDOM(sides(view.root)[0]!)!.dispatch({ changes: { from: 0, insert: "x" } }));
  await settled(() => app.pathMoved("", "b.txt"));
  assert.deepEqual(app.activeTab(), { kind: "file", checkout: "", path: "a.txt" });
  assert.equal(app.buffers.get(fileKey(app.fileRef({ path: "a.txt", checkout: "" })))?.text, "xone\n");
});
