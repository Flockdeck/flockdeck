// The annotate gutter: which commit each line is from, kept right while the
// file is edited.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorState, Text } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { annotation, blameField, blameGutter, blameOf, commitAt, setBlame } from "../src/editor/blame.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { BlameResult, CommitInfo } from "../../proto/ts/proto.ts";
import { button, mount, settled, window } from "./dom.ts";
import { ruleOf } from "./webfiles.ts";

after(() => window.happyDOM.close());

async function until(ok: () => boolean, ms = 10000): Promise<void> {
  const end = Date.now() + ms;
  while (!ok()) {
    if (Date.now() > end) throw new Error("timed out waiting");
    await settled();
  }
}

const info = (id: string, subject: string): CommitInfo => ({ id: id.repeat(40), parents: [], author: "Ada", email: "a@x", date: "2026-03-02T10:00:00Z", subject });
// Lines 1-2 from commit a, line 3 from b, line 4 not committed.
const blame: BlameResult = {
  commits: [info("a", "first"), info("b", "second")],
  ranges: [
    { line: 1, count: 2, commit: 0 },
    { line: 3, count: 1, commit: 1 },
    { line: 4, count: 1, commit: -1 },
  ],
};
const saved = "one\ntwo\nthree\nfour";

const named = (lines: readonly (number | null)[]) => lines.map((i) => (i === null ? "-" : "ab"[i]));

test("lines edited after the blame was read are not committed, and the rest keep their commits", () => {
  const cases: [string, string, string[]][] = [
    ["nothing changed", saved, ["a", "a", "b", "-"]],
    ["a character typed in a line", "one\ntwo!\nthree\nfour", ["a", "-", "b", "-"]],
    ["a line added above", "zero\none\ntwo\nthree\nfour", ["-", "a", "a", "b", "-"]],
    ["a line deleted", "one\nthree\nfour", ["a", "b", "-"]],
    ["two lines joined", "one\ntwothree\nfour", ["a", "-", "-"]],
  ];
  for (const [name, now, want] of cases) {
    assert.deepEqual(named(blameOf(blame, saved, Text.of(now.split("\n"))).lines), want, name);
  }
});

test("typing in the editor marks the line, and moves the lines below with it", () => {
  let state = EditorState.create({ doc: saved, extensions: [blameField] });
  state = state.update({ effects: setBlame.of(blameOf(blame, saved, state.doc)) }).state;
  state = state.update({ changes: { from: 0, insert: "new\n" } }).state;
  state = state.update({ changes: { from: state.doc.line(4).to, insert: "?" } }).state;
  assert.deepEqual(named(state.field(blameField)!.lines), ["-", "a", "a", "-", "-"]);
  assert.equal(commitAt(state.field(blameField), 2)?.subject, "first");
});

test("the gutter names a commit only where it changes", () => {
  const b = blameOf(blame, saved, Text.of(saved.split("\n")));
  assert.match(annotation(b, 1)!.text, /Ada$/);
  assert.equal(annotation(b, 2), undefined, "the same commit again");
  assert.match(annotation(b, 3)!.title, /^second\n/);
  assert.deepEqual(annotation(b, 4), { text: "Not committed", title: "Not committed", committed: false });
});

test("clicking a line in the gutter opens its commit", (t) => {
  const opened: string[] = [];
  const view = new EditorView({
    state: EditorState.create({ doc: saved, extensions: [blameField, blameGutter((c) => opened.push(c.subject))] }),
    parent: document.body,
  });
  t.after(() => view.destroy());
  view.dispatch({ effects: setBlame.of(blameOf(blame, saved, view.state.doc)) });
  const cells = [...view.dom.querySelectorAll(".cm-blame .cm-gutterElement")].filter((e) => e.textContent);
  assert.ok(cells.length >= 3, `gutter cells: ${cells.map((c) => c.textContent).join("|")}`);
  const third = cells.find((c) => c.querySelector("span")?.title.startsWith("second"))!;
  // happy-dom lays nothing out, so the click is placed on line 3 by hand.
  view.lineBlockAtHeight = () => view.lineBlockAt(view.state.doc.line(3).from);
  third.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true }));
  third.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
  assert.deepEqual(opened, ["second"]);
});

test("Annotate in the editor's menu shows the gutter, and the menu opens the commit of the line", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.txt": saved });
  host.blames.set("a.txt", blame);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  const menu = (at: number) => {
    const ed = view.root.querySelector(".cm-editor")!;
    const v = EditorView.findFromDOM(ed as HTMLElement)!;
    v.dispatch({ selection: { anchor: at } });
    // From the keyboard: no pointer position.
    view.root.querySelector(".editor-menu .editor")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
  };
  await settled(() => menu(0));
  await settled(() => button(view.root.querySelector("[role=menu]")!, "Annotate with git blame").click());
  assert.ok(host.calls.some((c) => c.method === "vcs.blame" && c.params.path === "a.txt"));
  await until(() => !!view.root.querySelector(".cm-blame"));
  assert.ok(view.root.querySelector(".cm-blame")?.textContent?.includes("Ada"), "no annotations shown");
  await settled(() => menu(saved.indexOf("three")));
  await settled(() => button(view.root.querySelector("[role=menu]")!, `Show commit ${"b".repeat(8)}`).click());
  assert.deepEqual(app.activeTab(), { kind: "commit", checkout: "", commit: "b".repeat(40) });
});

test("a line not committed is set apart by a colour that still reads, not by fading", () => {
  const rule = ruleOf("src/styles/shell.css", ".editor .cm-blame-none");
  assert.match(rule, /color: var\(--com\)/);
  assert.doesNotMatch(rule, /opacity/);
});
