// Navigation on both platforms' keys, and bookmarks that follow edits.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { keepEndings, syncText } from "../src/editor/buffertext.ts";
import { bookmarkField, bookmarkLines, fromOutside, setBookmarks } from "../src/editor/bookmarks.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { bindingOf, comboLabel, rebind, refused } from "../src/settings/model.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const press = (code: string, m: { alt?: boolean; ctrl?: boolean; meta?: boolean; shift?: boolean }): Key => ({
  code, key: "", altKey: !!m.alt, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift,
});

test("on a Mac, Back, Forward and Structure leave Option to type characters", () => {
  const mac = (k: Key, focus: "editor" | "terminal" = "editor") => actionFor(k, focus, true);
  // Option+- is an en dash, Option+= a not-equal sign and Option+7 a pilcrow.
  assert.equal(mac(press("Minus", { alt: true })), undefined);
  assert.equal(mac(press("Equal", { alt: true })), undefined);
  assert.equal(mac(press("Digit7", { alt: true }), "terminal"), undefined);
  assert.deepEqual(mac(press("BracketLeft", { meta: true })), { type: "go", step: -1 });
  assert.deepEqual(mac(press("BracketRight", { meta: true })), { type: "go", step: 1 });
  assert.deepEqual(mac(press("Digit7", { meta: true, shift: true }), "terminal"), { type: "tool", tool: "structure" });
  assert.deepEqual(mac(press("KeyE", { meta: true })), { type: "commandBox", chip: "Recent files" });
  assert.equal(comboLabel(bindingOf("back", {}, true), true), "Cmd+[");
});

test("on Windows and Linux the defaults stay as they were", () => {
  const pc = (k: Key) => actionFor(k, "editor", false);
  assert.deepEqual(pc(press("Minus", { alt: true })), { type: "go", step: -1 });
  assert.deepEqual(pc(press("Equal", { alt: true })), { type: "go", step: 1 });
  assert.deepEqual(pc(press("Digit7", { alt: true })), { type: "tool", tool: "structure" });
  assert.deepEqual(pc(press("KeyE", { ctrl: true })), { type: "commandBox", chip: "Recent files" });
  assert.equal(pc(press("BracketLeft", { ctrl: true })), undefined);
});

test("the key rules know which platform they are on", () => {
  // A terminal never gets Cmd, so a terminal's action may have it on a Mac only.
  assert.equal(refused("structure", "Mod+Shift+Digit7", undefined, true), undefined);
  assert.equal(refused("structure", "Mod+Shift+Digit7", undefined, false), "This one works from a terminal, so it needs Alt.");
  // Chrome picks tabs with these; macOS takes screenshots with Cmd+Shift+3 to 6.
  for (const combo of ["Mod+Digit7", "Mod+Shift+Digit4", "Mod+Shift+BracketLeft", "Mod+Minus"]) assert.equal(refused("back", combo, undefined, true), "The browser uses that one.", combo);
  // Giving an action its own platform's default drops the change.
  assert.deepEqual(rebind({ back: "Alt+Shift+KeyH" }, "back", "Mod+BracketLeft", true), {});
  assert.deepEqual(rebind({}, "back", "Mod+BracketLeft", false), { back: "Mod+BracketLeft" });
});

const editor = (doc: string, lines: number[]) => {
  const s = EditorState.create({ doc, extensions: [bookmarkField] });
  return s.update({ effects: setBookmarks.of(lines) }).state;
};

test("bookmarks move with the lines they are on, and keep their numbers when the text is replaced from outside", () => {
  let s = editor("a\nb\nc\nd\n", [2, 4]);
  s = s.update({ changes: { from: 0, insert: "new\n" } }).state;
  assert.deepEqual(bookmarkLines(s), [3, 5]);
  // Two bookmarked lines joined are one bookmark.
  s = s.update({ changes: { from: s.doc.line(3).to, to: s.doc.line(5).from } }).state;
  assert.deepEqual(bookmarkLines(s), [3]);
  const outside = editor("a\nb\nc\nd\n", [2, 4]);
  const reloaded = outside.update({ changes: { from: 0, to: outside.doc.length, insert: "A\nB\nC\nD\n" }, annotations: fromOutside.of(true) }).state;
  assert.deepEqual(bookmarkLines(reloaded), [2, 4]);
});

test("a file changed on disk keeps the caret and bookmarks on their lines when lines are added above them", () => {
  const view = new EditorView({ state: EditorState.create({ doc: "a\nb\nc\nd\n", extensions: [bookmarkField, keepEndings("a\n")], selection: { anchor: 4 } }) });
  view.dispatch({ effects: setBookmarks.of([3, 4]) });
  assert.ok(syncText(view, "new\na\nb\nc\nD\n", fromOutside.of(true)));
  assert.equal(view.state.sliceDoc(), "new\na\nb\nc\nD\n");
  // The caret was at the start of c, now line 4; c's bookmark follows it.
  assert.equal(view.state.doc.lineAt(view.state.selection.main.head).number, 4);
  // d was rewritten as D: a mark on a line that changed keeps its number.
  assert.deepEqual(bookmarkLines(view.state), [4]);
  view.destroy();
});

test("a file's editor marks its bookmarks, and an edit moves them and saves where they went", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "one\ntwo\nthree\n" });
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await settled();
  app.open({ kind: "file", path: "a.ts", checkout: "" });
  app.desk.nav.moveBookmarks({ checkout: "", path: "a.ts" }, [2]);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".cm-bookmark").length === 1);
  const cm = EditorView.findFromDOM(view.root.querySelector(".cm-editor") as HTMLElement)!;
  await settled(() => cm.dispatch({ changes: { from: 0, insert: "zero\n" } }));
  assert.deepEqual(app.desk.nav.store.get().bookmarks.map((b) => b.line), [3]);
  assert.match(storage.getItem("flockdeck.bookmarks." + app.state.projectId) ?? "", /"line":3/);

  await settled(() => app.desk.nav.setMnemonic({ checkout: "", path: "a.ts", line: 3, col: 1 }, "5"));
  await until(() => view.root.querySelector(".cm-bookmark")?.textContent === "5");
  await settled(() => cm.dispatch({ changes: { from: 0, insert: "minus\n" } }));
  assert.deepEqual(app.desk.nav.store.get().bookmarks, [{ checkout: "", path: "a.ts", line: 4, col: 1, mnemonic: "5" }], "it keeps its mnemonic as it moves");
  assert.equal(view.root.querySelector(".cm-bookmark")?.textContent, "5");
});
