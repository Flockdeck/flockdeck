// Navigation: Back and Forward through the places the caret jumped from, the
// files and places seen last, and bookmarks that follow edits, on both
// platforms' keys.
import { mount, settled, until } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { BookmarksView } from "../src/nav/BookmarksView.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { jumped, markNamed, maxPlaces, movedTo, parsePlaces, step, toggled, withMnemonic, emptyTrail, type Place } from "../src/nav/places.ts";
import { refused, bindingOf, comboLabel, rebind } from "../src/settings/model.ts";
import { settle } from "./fakedesk.ts";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { keepEndings, syncText } from "../src/editor/buffertext.ts";
import { bookmarkField, bookmarkLines, fromOutside, setBookmarks } from "../src/editor/bookmarks.ts";
import { FileTab } from "../src/files/FileTabs.tsx";

const at = (path: string, line: number, col = 1): Place => ({ checkout: "", path, line, col });

test("the trail keeps one place per line, steps both ways and forgets Forward on a new jump", () => {
  let t = jumped(jumped(jumped(emptyTrail(), at("a", 1)), at("a", 1)), at("b", 2));
  assert.deepEqual(t.back, [at("a", 1), at("b", 2)]);
  const back = step(t, at("c", 3), -1)!;
  assert.deepEqual(back.to, at("b", 2));
  assert.deepEqual(back.trail.forward, [at("c", 3)]);
  const fwd = step(back.trail, at("b", 2), 1)!;
  assert.deepEqual(fwd.to, at("c", 3));
  // Back from the line a place is on passes it over.
  assert.deepEqual(step(t, at("b", 2, 9), -1)!.to, at("a", 1));
  assert.equal(step(emptyTrail(), at("a", 1), -1), undefined);
  t = jumped(back.trail, at("d", 4));
  assert.deepEqual(t.forward, []);
  for (let i = 0; i < 2 * maxPlaces; i++) t = jumped(t, at("f", i + 1));
  assert.equal(t.back.length, maxPlaces);
});

test("a bookmark goes on a line and comes off it, and damaged storage gives nothing", () => {
  const marks = toggled(toggled([], at("a", 3, 7)), at("b", 1));
  assert.deepEqual(marks, [at("a", 3), at("b", 1)]);
  assert.deepEqual(toggled(marks, at("a", 3, 2)), [at("b", 1)]);
  assert.deepEqual(parsePlaces("{", true, maxPlaces), []);
  assert.deepEqual(parsePlaces('{"length":5}', true, maxPlaces), []);
  assert.deepEqual(parsePlaces('[{"checkout":"","path":"a","line":0,"col":1},{"checkout":"","path":"b","line":2,"col":1},{"path":3},null]', true, maxPlaces), [at("b", 2)]);
});

test("a mnemonic belongs to one bookmark, moves with its line, and is read back only when sane", () => {
  const named = (p: Place, mnemonic: string): Place => ({ ...p, mnemonic });
  let marks = withMnemonic([at("a", 3)], at("b", 5, 4), "1");
  assert.deepEqual(marks, [at("a", 3), named(at("b", 5), "1")], "a line without a bookmark gets one");
  marks = withMnemonic(marks, at("a", 3), "1");
  assert.deepEqual(marks, [named(at("a", 3), "1"), at("b", 5)], "another bookmark gives it up");
  assert.deepEqual(withMnemonic(marks, at("a", 3), undefined), [at("a", 3), at("b", 5)]);
  assert.equal(markNamed(marks, "1"), marks[0]);
  assert.equal(markNamed([named(at("a", 1), "K")], "k")?.path, "a", "either case");
  assert.equal(markNamed(marks, "1a"), undefined);

  const two = [named(at("a", 2), "A"), at("a", 6), named(at("b", 1), "B")];
  assert.deepEqual(movedTo(two, at("a", 0), [3, 7]), [named(at("b", 1), "B"), named(at("a", 3), "A"), at("a", 7)], "each keeps its own when all move");
  assert.deepEqual(movedTo(two, at("a", 0), [6]), [named(at("b", 1), "B"), at("a", 6)], "the line with the mnemonic went");

  const stored = JSON.stringify([named(at("a", 1), "7"), named(at("b", 1), "7"), named(at("c", 1), "ab"), named(at("d", 1), "q")]);
  assert.deepEqual(parsePlaces(stored, true, maxPlaces), [named(at("a", 1), "7"), at("b", 1), at("c", 1), at("d", 1)]);
});

test("a stored list keeps at most its size, only a place's fields, and sane lines and paths", () => {
  const many = JSON.stringify(Array.from({ length: 100_000 }, (_, i) => ({ checkout: "", path: `f${i}`, line: 1, col: 1, extra: "x".repeat(10) })));
  const got = parsePlaces(many, true, maxPlaces);
  assert.equal(got.length, maxPlaces);
  assert.deepEqual(got[0], at("f0", 1));
  const odd = [
    { checkout: "", path: "far", line: 1e300, col: 1 },
    { checkout: "", path: "x".repeat(5000), line: 1, col: 1 },
    { checkout: "", path: "", line: 1, col: 1 },
    { checkout: "", path: "ok", line: 2, col: 3 },
  ];
  const kept = parsePlaces(JSON.stringify(odd), true, maxPlaces);
  assert.deepEqual(kept, [at("ok", 2, 3)]);
  assert.deepEqual(Object.keys(parsePlaces('[{"checkout":"","path":"a","line":1,"col":1}]', false, maxPlaces)[0]!), ["checkout", "path"]);
});

test("the keys are Alt and Ctrl ones the browser does not keep, and they can be rebound", () => {
  const key = (code: string, mods: { alt?: boolean; ctrl?: boolean; shift?: boolean }) =>
    actionFor({ code, key: "", altKey: !!mods.alt, ctrlKey: !!mods.ctrl, metaKey: false, shiftKey: !!mods.shift }, "editor", false);
  assert.deepEqual(key("Minus", { alt: true }), { type: "go", step: -1 });
  assert.deepEqual(key("Equal", { alt: true }), { type: "go", step: 1 });
  assert.deepEqual(key("KeyE", { ctrl: true }), { type: "commandBox", chip: "Recent files" });
  assert.deepEqual(key("F2", { ctrl: true }), { type: "toggleBookmark" });
  assert.deepEqual(key("F2", { alt: true, shift: true }), { type: "mnemonicBookmark" });
  assert.equal(refused("mnemonicBookmark", "Alt+Shift+F2", undefined, false), undefined);
  assert.equal(refused("mnemonicBookmark", "Mod+Alt+F2", undefined, true), undefined);
  // Browser zoom stays the browser's.
  assert.equal(refused("back", "Mod+Minus"), "The browser uses that one.");
  assert.equal(refused("back", "Alt+Shift+Minus"), undefined);
  assert.deepEqual(actionFor({ code: "KeyH", key: "h", altKey: true, ctrlKey: false, metaKey: false, shiftKey: true }, "other", false, { back: "Alt+Shift+KeyH" }), { type: "go", step: -1 });
});

async function desk(storage = memoryStorage()) {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.txt": "one\ntwo\n", "b.txt": "uno\ndos\ntres\n", "c.txt": "x\n" });
  const app = deskController(createClient(host.connect), storage);
  await settle();
  return { app, storage, done: () => app.dispose() };
}

test("Back and Forward return to where the caret was before a jump", async (t) => {
  const { app, done } = await desk();
  t.after(done);
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  app.store.set({ cursor: { line: 2, col: 3 } });
  // Go to definition, a search result or a TODO item: a file at a line.
  app.open({ kind: "file", path: "b.txt", checkout: "", line: 3, col: 1 });
  app.store.set({ cursor: { line: 3, col: 1 } });
  app.desk.nav.go(-1);
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.txt", checkout: "", line: 2, col: 3 });
  app.store.set({ cursor: { line: 2, col: 3 } });
  app.desk.nav.go(1);
  assert.deepEqual(app.activeTab(), { kind: "file", path: "b.txt", checkout: "", line: 3, col: 1 });
  // Moving within a line is no jump.
  app.store.set({ cursor: { line: 3, col: 1 } });
  app.open({ kind: "file", path: "b.txt", checkout: "", line: 3, col: 4 });
  assert.equal(app.desk.nav.store.get().trail.back.length, 1);
});

test("recent files, recent places and bookmarks are kept for the project across a reload", async (t) => {
  const storage = memoryStorage();
  const first = await desk(storage);
  const { app } = first;
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  app.open({ kind: "file", path: "b.txt", checkout: "" });
  app.store.set({ cursor: { line: 2, col: 1 } });
  app.desk.nav.toggleBookmark();
  // The mark beside the line is all a sighted person gets; a screen reader is told.
  assert.equal(app.desk.nav.store.get().said, "Bookmarked line 2.");
  app.desk.nav.toggleBookmark();
  assert.equal(app.desk.nav.store.get().said, "Deleted the bookmark on line 2.");
  app.desk.nav.toggleBookmark();
  app.open({ kind: "file", path: "c.txt", checkout: "", line: 1, col: 1 });
  const { files, locations, bookmarks } = app.desk.nav.store.get();
  assert.deepEqual(files.map((f) => f.path), ["c.txt", "b.txt", "a.txt"]);
  assert.deepEqual(locations.map((p) => `${p.path}:${p.line}`), ["c.txt:1", "b.txt:2", "a.txt:1"]);
  assert.deepEqual(bookmarks, [at("b.txt", 2)]);
  first.done();

  const again = await desk(storage);
  t.after(again.done);
  assert.deepEqual(again.app.desk.nav.store.get().bookmarks, [at("b.txt", 2)]);
  assert.equal(again.app.desk.nav.store.get().files[0]?.path, "c.txt");
  // Nothing on screen to bookmark.
  again.app.setLayout({ groups: [{ tabs: [], active: 0 }], focused: 0, ratios: [1] });
  again.app.desk.nav.toggleBookmark();
  assert.match(again.app.state.toast!.text, /Put the caret on a line/);
});

test("Recent files lists the files before the one on screen, and Bookmarks the lines with their text", { timeout: 20000 }, async (t) => {
  const { app, done } = await desk();
  t.after(done);
  await app.buffers.open({ projectId: app.state.projectId!, checkout: "", path: "b.txt" });
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  app.open({ kind: "file", path: "b.txt", checkout: "" });
  app.store.set({ cursor: { line: 3, col: 1 } });
  app.desk.nav.toggleBookmark();
  app.store.set({ command: { chip: "Recent files" } });
  let view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  const rows = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  assert.deepEqual(rows(), ["Filea.txt"]);
  await settled(() => (view.root.querySelector(".command-row") as HTMLButtonElement).click());
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.txt", checkout: "" });
  await view.unmount();

  app.store.set({ command: { chip: "Bookmarks" } });
  view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  assert.deepEqual(rows(), ["Lineb.txt:3tres"]);

  // A mnemonic is asked for on the caret's line and shown before the place.
  app.store.set({ cursor: { line: 1, col: 1 } });
  app.desk.askBookmarkMnemonic();
  const d = app.state.dialog;
  assert.ok(d?.kind === "rename" && d.value === "");
  await assert.rejects(d.run("%"), /one digit or letter/);
  await d.run("q");
  assert.equal(app.desk.nav.store.get().said, "Bookmarked line 1 as Q.");
  await settled();
  assert.deepEqual(rows(), ["Lineb.txt:3tres", "LineQ  a.txt:1"]);
});

test("the Bookmarks view lists the bookmarks by file and line, goes to one, and removes one", { timeout: 20000 }, async (t) => {
  const { app, done } = await desk();
  t.after(done);
  await app.buffers.open({ projectId: app.state.projectId!, checkout: "", path: "b.txt" });
  app.desk.nav.setMnemonic(at("b.txt", 3), "2");
  app.desk.nav.moveBookmarks({ checkout: "", path: "a.txt" }, [2]);
  app.desk.nav.setMnemonic(at("b.txt", 1), undefined);
  const view = await mount(h(App.Provider, { value: app }, h(BookmarksView, {})));
  t.after(() => view.unmount());
  const groups = () => [...view.root.querySelectorAll<HTMLElement>("[role=group]")].map((g) => [g.getAttribute("aria-label"), [...g.querySelectorAll(".lsp-row")].map((r) => r.textContent)]);
  assert.deepEqual(groups(), [["a.txt", ["line 2"]], ["b.txt", ["line 1uno", "2 line 3tres"]]]);
  await settled(() => (view.root.querySelectorAll<HTMLButtonElement>(".lsp-row")[2]!).click());
  assert.deepEqual(app.activeTab(), { kind: "file", path: "b.txt", checkout: "", line: 3, col: 1 });
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Delete the bookmark on line 2 of a.txt"]')!.click());
  assert.deepEqual(groups(), [["b.txt", ["line 1uno", "2 line 3tres"]]]);
  // One Tab stop; Down moves and Delete removes from the keyboard.
  const rows = () => [...view.root.querySelectorAll<HTMLButtonElement>(".bookmark-item")];
  assert.deepEqual(rows().map((r) => r.tabIndex), [0, -1]);
  rows()[0]!.focus();
  await settled(() => rows()[0]!.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true })));
  assert.equal(document.activeElement, rows()[1]);
  await settled(() => rows()[1]!.dispatchEvent(new KeyboardEvent("keydown", { key: "Delete", bubbles: true })));
  assert.deepEqual(groups(), [["b.txt", ["line 1uno"]]]);
});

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
