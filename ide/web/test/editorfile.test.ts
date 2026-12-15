// A file's editor in the window: its settings and what it asks the language server.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { EditorView } from "@codemirror/view";
import { undo } from "@codemirror/commands";
import { useAppPick } from "../src/app/ctx.ts";
import { tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fileKey } from "../src/files/buffers.ts";
import { mount, settled, until, window } from "./dom.ts";
import { parsedView } from "./parsed.ts";

async function open(t: { after(f: () => unknown): void }, files: Record<string, string>, path: string) {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path, checkout: "" } }), h(Dialogs, {})));
  t.after(() => view.unmount());
  // The editor's code loads the first time a file opens.
  await until(() => !!view.root.querySelector(".cm-editor"));
  return { app, host, view };
}

test("the fold markers and the sticky lines follow their settings", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "function a() {\n  one;\n}\n" }, "a.ts");
  assert.ok(view.root.querySelector(".cm-foldGutter"), "no fold markers by default");
  assert.ok(view.root.querySelector(".cm-sticky"), "no sticky lines by default");
  await settled(() => app.saveSettings({ editor: { foldGutter: false, inlayHints: false, stickyLines: false } }));
  assert.ok(view.root.querySelector(".cm-foldGutter") === null, "the fold markers stayed after they were turned off");
  assert.ok(view.root.querySelector(".cm-sticky") === null, "the sticky lines stayed after they were turned off");
});

test("Reformat code makes the server's edits in the buffer and leaves it unsaved", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let a = 1;   \nlet b = 2;\n" }, "a.ts");
  const content = view.root.querySelector<HTMLElement>(".cm-content")!;
  const ctrlAltL = new KeyboardEvent("keydown", { code: "KeyL", key: "l", ctrlKey: true, altKey: true, bubbles: true, cancelable: true });
  // As a browser reports it: happy-dom has AltGraph for every Alt.
  Object.defineProperty(ctrlAltL, "getModifierState", { value: () => false });
  await settled(() => content.dispatchEvent(ctrlAltL));
  const b = app.buffers.get(fileKey(app.fileRef({ path: "a.ts", checkout: "" })))!;
  assert.equal(b.text, "let a = 1;\nlet b = 2;\n");
  assert.equal(b.saved, "let a = 1;   \nlet b = 2;\n", "the format was saved");
});

test("an edit to the file in another view, such as a comparison beside it, shows in its tab", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.txt": "one\ntwo\n" }, "a.txt");
  const k = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  await until(() => app.buffers.get(k)?.status === "ready");
  await settled(() => app.buffers.edit(k, "one\nTWO\n"));
  const cm = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  assert.equal(cm.state.sliceDoc(), "one\nTWO\n");
  // Typing here then keeps the other view's edit.
  await settled(() => cm.dispatch({ changes: { from: 0, insert: "> " } }));
  assert.equal(app.buffers.get(k)!.text, "> one\nTWO\n");
});

test("a key typed after another view's edit is drawn, but before the editor takes it in, is kept", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.txt": "one\ntwo\n" }, "a.txt");
  const k = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  await until(() => app.buffers.get(k)?.status === "ready");
  const cm = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  app.buffers.edit(k, "one\nTWO\n");
  // The tab draws with the new text on the next tick; its effect runs after the frame.
  await new Promise<void>((r) => queueMicrotask(r));
  await new Promise<void>((r) => queueMicrotask(r));
  assert.equal(cm.state.sliceDoc(), "one\ntwo\n", "the effect had already run");
  cm.dispatch({ changes: { from: 0, insert: "> " }, userEvent: "input.type" });
  await settled();
  // The keystroke went to the buffer with the text the editor showed; it is
  // not undone by the older edit the tab was drawn with.
  assert.equal(cm.state.sliceDoc(), "> one\ntwo\n");
  assert.equal(app.buffers.get(k)!.text, "> one\ntwo\n");
});

test("a file moved while open keeps its caret and undo in the tab that follows it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "one\ntwo\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  // The active tab's editor, drawn again for the file the tab now shows.
  function Active() {
    useAppPick("layout");
    const tab = app.activeTab();
    return tab?.kind === "file" ? h(FileTab, { key: tabId(tab), tab }) : null;
  }
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(Active, {})));
  t.after(() => view.unmount());
  const editor = () => {
    const el = view.root.querySelector<HTMLElement>(".cm-editor");
    return el && EditorView.findFromDOM(el);
  };
  await until(() => !!editor());
  const k = fileKey(app.fileRef({ path: "a.txt", checkout: "" }));
  await settled(() => editor()!.dispatch({ changes: { from: 0, insert: "> " }, selection: { anchor: 5 }, userEvent: "input.type" }));
  assert.ok(await app.buffers.save(k));
  await app.transport.call("files.rename", { projectId: p.id, checkout: "", path: "a.txt", to: "b.txt" });
  await settled(() => app.pathMoved("", "a.txt", "b.txt"));
  await until(() => editor()?.contentDOM.getAttribute("aria-label") === "b.txt");
  const moved = editor()!;
  assert.equal(moved.state.sliceDoc(), "> one\ntwo\n");
  assert.equal(moved.state.selection.main.head, 5);
  await settled(() => undo(moved));
  assert.equal(app.buffers.get(fileKey(app.fileRef({ path: "b.txt", checkout: "" })))!.text, "one\ntwo\n");
});

const key = (init: KeyboardEventInit) => {
  const e = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(e, "getModifierState", { value: () => false });
  return e;
};
const button = (root: HTMLElement, text: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === text)!;

test("Shift+F6 renames after a preview of every file it changes, and saves them", { timeout: 20000 }, async (t) => {
  const { app, host, view } = await open(t, { "a.ts": "let oops = 1;\n", "b.ts": "oops();\n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 5 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "F6", code: "F6", shiftKey: true })));
  await until(() => !!view.root.querySelector("[role=dialog] input"));
  const input = view.root.querySelector<HTMLInputElement>("[role=dialog] input")!;
  assert.equal(input.value, "oops", "the name the server says a rename changes");
  input.value = "fine";
  await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
  await settled(() => button(view.root, "Rename").click());
  await until(() => view.root.querySelector("[role=dialog] h2")?.textContent === "Rename to fine");
  const dialog = view.root.querySelector<HTMLElement>("[role=dialog]")!;
  assert.match(dialog.textContent ?? "", /2 changes in 2 files\./);
  assert.deepEqual([...dialog.querySelectorAll(".replace-file > b")].map((b) => b.textContent), ["a.ts", "b.ts"]);
  assert.equal(host.files.get(app.state.projectId!)!.get("b.ts")!.text, "oops();\n", "nothing changes before the preview is accepted");
  await settled(() => button(dialog, "Rename").click());
  await until(() => !view.root.querySelector("[role=dialog]"));
  const disk = host.files.get(app.state.projectId!)!;
  assert.equal(disk.get("a.ts")!.text, "let fine = 1;\n");
  assert.equal(disk.get("b.ts")!.text, "fine();\n");
  assert.equal(app.state.toast?.text, "Renamed in 2 files and saved.");
});

test("a rename where there is nothing to rename says so and asks nothing", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let oops = 1;   \n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 15 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "F6", code: "F6", shiftKey: true })));
  await settled();
  assert.ok(view.root.querySelector("[role=dialog]") === null);
  assert.equal(app.state.dialog, undefined);
  assert.match(app.state.toast?.text ?? "", /nothing here to rename/);
});

const type = async (editor: EditorView, text: string) => {
  const at = editor.state.selection.main.head;
  await settled(() => editor.dispatch({ changes: { from: at, insert: text }, selection: { anchor: at + text.length }, userEvent: "input.type" }));
};

test("typing a call shows its signature with the argument being typed, until Escape", { timeout: 20000 }, async (t) => {
  const { view } = await open(t, { "a.ts": "let n = \n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 8 } }));
  const card = () => view.root.querySelector(".lsp-signature");
  await type(editor, "add");
  assert.equal(card(), null, "no call yet");
  await type(editor, "(");
  await until(() => !!card());
  assert.equal(card()!.querySelector("b")?.textContent, "a: number");
  assert.match(card()!.textContent ?? "", /Adds two numbers\./);
  await type(editor, "1, ");
  await until(() => card()?.querySelector("b")?.textContent === "b: number");
  await type(editor, "2)");
  await until(() => !card());
  // Asked for by key, and closed by Escape.
  await settled(() => editor.dispatch({ selection: { anchor: 13 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: " ", code: "Space", ctrlKey: true, shiftKey: true })));
  await until(() => !!card());
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "Escape", code: "Escape" })));
  assert.equal(card(), null);
});

test("inlay hints are off by default, and show once turned on", { timeout: 20000 }, async (t) => {
  const { app, host, view } = await open(t, { "a.ts": "let n = 1;\n" }, "a.ts");
  const hints = () => [...view.root.querySelectorAll(".lsp-hint")].map((h) => h.textContent);
  await settled();
  await new Promise((r) => setTimeout(r, 50));
  await settled();
  assert.deepEqual(hints(), []);
  assert.equal(host.hintsAsked, 0, "nothing is asked of the server while they are off");
  await settled(() => app.saveSettings({ editor: { foldGutter: true, inlayHints: true, stickyLines: true } }));
  await until(() => hints().length === 1);
  assert.deepEqual(hints(), [": number"]);
  await settled(() => app.saveSettings({ editor: { foldGutter: true, inlayHints: false, stickyLines: true } }));
  await until(() => hints().length === 0);
});

test("Alt+Enter on a problem offers the server's fixes, and one is made in the buffer", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let a = oops;\n" }, "a.ts");
  await until(() => !!view.root.querySelector(".lsp-error"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 10 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "Enter", code: "Enter", altKey: true })));
  await until(() => !!view.root.querySelector(".lsp-fixes button"));
  await settled(() => view.root.querySelector<HTMLElement>(".lsp-fixes button")!.click());
  await until(() => app.buffers.get(fileKey(app.fileRef({ path: "a.ts", checkout: "" })))!.text === "let a = ok;\n");
});

test("Ctrl+Alt+Shift+T lists only the server's refactorings of the selection, and one is made", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let a = 1 + 2;\n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  const refactor = () => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "T", code: "KeyT", ctrlKey: true, altKey: true, shiftKey: true }));
  await settled(() => editor.dispatch({ selection: { anchor: 2 } }));
  await settled(refactor);
  await until(() => view.root.querySelector(".lsp-fixes")?.textContent === "No refactorings here");
  // Nothing to choose: a note read out as it shows, not an empty menu, and Esc in the editor closes it.
  assert.equal(view.root.querySelector(".lsp-fixes")!.getAttribute("role"), "status");
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "Escape", code: "Escape" })));
  await until(() => !view.root.querySelector(".lsp-fixes"));
  await settled(() => editor.dispatch({ selection: { anchor: 8, head: 13 } }));
  await settled(refactor);
  await until(() => !!view.root.querySelector(".lsp-fixes button"));
  assert.equal(view.root.querySelector(".lsp-fixes")!.getAttribute("role"), "menu");
  assert.equal(view.root.querySelector(".lsp-fixes")!.getAttribute("aria-label"), "Refactorings");
  assert.deepEqual([...view.root.querySelectorAll(".lsp-fixes button")].map((b) => b.textContent), ["Extract to constant"], "the quick fix is left out");
  await settled(() => view.root.querySelector<HTMLElement>(".lsp-fixes button")!.click());
  await until(() => app.buffers.get(fileKey(app.fileRef({ path: "a.ts", checkout: "" })))!.text === "let a = extracted;\n");
});

test("the breadcrumb names the function the cursor is in, and a click on it goes to its name", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "class A {\n  run() {\n    one;\n  }\n}\n" }, "a.ts");
  const editor = parsedView(EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!);
  await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.line(3).from + 4 } }));
  const crumbs = [...view.root.querySelectorAll<HTMLButtonElement>(".crumbs button")];
  assert.deepEqual(crumbs.map((b) => b.textContent), ["A", "run"]);
  const opened: unknown[] = [];
  app.open = ((tab: unknown) => void opened.push(tab)) as typeof app.open;
  crumbs[1]!.click();
  assert.deepEqual(opened, [{ kind: "file", path: "a.ts", checkout: "", line: 2, col: 3 }]);
});

test("a file an agent renames on disk while it is open, with nothing unsaved, goes with its tab, caret and undo", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "one\ntwo\n", "c.txt": "other\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  function Active() {
    useAppPick("layout");
    const tab = app.activeTab();
    return tab?.kind === "file" ? h(FileTab, { key: tabId(tab), tab }) : null;
  }
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(Active, {})));
  t.after(() => view.unmount());
  const editor = () => {
    const el = view.root.querySelector<HTMLElement>(".cm-editor");
    return el && EditorView.findFromDOM(el);
  };
  await until(() => !!editor());
  await settled(() => editor()!.dispatch({ changes: { from: 0, insert: "> " }, selection: { anchor: 5 }, userEvent: "input.type" }));
  assert.ok(await app.buffers.save(fileKey(app.fileRef({ path: "a.txt", checkout: "" }))));
  // As `git mv` or `mv` from an agent's shell: one batch names both paths.
  const files = host.files.get(p.id)!;
  files.set("lib/b.txt", files.get("a.txt")!);
  files.delete("a.txt");
  host.emit("files.changed", { projectId: p.id, paths: ["c.txt", "a.txt", "lib/b.txt"] });
  await until(() => editor()?.contentDOM.getAttribute("aria-label") === "lib/b.txt");
  const moved = editor()!;
  assert.equal(moved.state.selection.main.head, 5);
  assert.equal(view.root.textContent!.includes("Deleted on disk"), false);
  await settled(() => undo(moved));
  assert.equal(app.buffers.get(fileKey(app.fileRef({ path: "lib/b.txt", checkout: "" })))!.text, "one\ntwo\n");
});

test("Merge with conflicts opens the merge view in the file's tab, and Done gives the file back unsaved", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "one\ntwo\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const tab = { kind: "file" as const, path: "a.txt", checkout: "" };
  app.open(tab);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab })));
  t.after(() => view.unmount());
  const k = fileKey(app.fileRef(tab));
  await until(() => app.buffers.get(k)?.status === "ready");
  app.buffers.edit(k, "mine\ntwo\n");
  host.touch(p.id, "a.txt", "theirs\ntwo\n");
  await until(() => button(view.root, "Merge") !== undefined);
  await settled(() => button(view.root, "Merge").click());
  await until(() => view.root.querySelector(".merge-editor") !== null);
  assert.match(view.root.textContent!, /a\.txt changed on disk and in your unsaved text\. Conflict 1 of 1\./);
  assert.ok(button(view.root, "Done").getAttribute("aria-disabled") === "true" || button(view.root, "Done").disabled, "markers remain");
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Keep the file on disk for conflict 1"]')!.click());
  await until(() => !/<<<<<<</.test(app.buffers.get(k)!.text));
  await settled(() => button(view.root, "Done").click());
  await until(() => view.root.querySelector(".merge-editor") === null && view.root.querySelector(".cm-editor") !== null);
  assert.equal(app.buffers.get(k)!.text, "theirs\ntwo\n");
  assert.equal(app.buffers.get(k)!.merging, undefined);
});

/** A desk with a.txt open in its active tab, drawn again as the tab moves. */
async function moving(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "one\ntwo\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  function Active() {
    useAppPick("layout");
    const tab = app.activeTab();
    return tab?.kind === "file" ? h(FileTab, { key: tabId(tab), tab }) : null;
  }
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(Active, {})));
  t.after(() => view.unmount());
  const k = (path: string) => fileKey(app.fileRef({ path, checkout: "" }));
  await until(() => app.buffers.get(k("a.txt"))?.status === "ready");
  const files = host.files.get(p.id)!;
  const rename = (batches: string[][]) => {
    files.set("lib/b.txt", files.get("a.txt")!);
    files.delete("a.txt");
    for (const paths of batches) host.emit("files.changed", { projectId: p.id, paths });
  };
  return { app, view, k, rename };
}

test("an open file's delete and its text's appearing elsewhere, in two changes, are followed as one rename", { timeout: 20000 }, async (t) => {
  const { app, k, rename } = await moving(t);
  rename([["a.txt"], ["lib/b.txt"]]);
  await until(() => app.activeTab()?.kind === "file" && (app.activeTab() as { path: string }).path === "lib/b.txt");
  assert.equal(app.buffers.get(k("a.txt")), undefined);
});

test("an open file with unsaved edits renamed on disk says where it went, and Follow takes the edits there", { timeout: 20000 }, async (t) => {
  const { app, view, k, rename } = await moving(t);
  app.buffers.edit(k("a.txt"), "mine\n");
  rename([["a.txt", "lib/b.txt"]]);
  await until(() => /Moved on disk/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /The file was moved to lib\/b\.txt while you had unsaved edits\./);
  assert.equal((app.activeTab() as { path: string }).path, "a.txt", "nothing moves until asked");
  await settled(() => button(view.root, "Follow it there").click());
  await until(() => app.buffers.get(k("lib/b.txt"))?.text === "mine\n");
  assert.equal((app.activeTab() as { path: string }).path, "lib/b.txt");
  assert.equal(app.buffers.get(k("lib/b.txt"))!.saved, "one\ntwo\n", "unsaved over the file where it went");
});
