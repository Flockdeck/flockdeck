// Paste from history: what copy and cut take in the editor, kept in memory,
// and the picker Ctrl+Shift+V opens to paste one of them.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorSelection, EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { ClipHistory, clipLabel, clips, clipsKept, copiedText } from "../src/editor/clips.ts";
import type { Storage } from "../src/app/storage.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

test("the history keeps the last 20 texts, newest first, each once", () => {
  const history = new ClipHistory();
  for (let i = 0; i < 25; i++) history.add(`text ${i}`);
  history.add("text 20");
  history.add("");
  assert.equal(history.list().length, clipsKept);
  assert.deepEqual(history.list().slice(0, 3), ["text 20", "text 24", "text 23"]);
  assert.ok(!history.list().includes("text 4"), "the oldest are dropped");
});

test("a copy takes each selection, or with none each caret's line, and the label is its first line", () => {
  const state = (doc: string, ranges: [number, number][]) =>
    EditorState.create({ doc, selection: EditorSelection.create(ranges.map(([a, b]) => EditorSelection.range(a, b))), extensions: EditorState.allowMultipleSelections.of(true) });
  assert.equal(copiedText(state("one\ntwo\nthree", [[0, 3], [8, 13]])), "one\nthree");
  assert.equal(copiedText(state("one\ntwo", [[5, 5]])), "two\n");
  assert.equal(clipLabel("\n  func main() {\n}\n"), "func main() { (3 lines)");
  assert.equal(clipLabel("x".repeat(80)), "x".repeat(57) + "...");
  assert.equal(clipLabel("a‮b"), "a\\u{202e}b", "a file's text is shown spelled out");
});

test("Ctrl+Shift+V lists what was copied in the editor, pastes the one chosen, and nothing is stored", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "const secret = 'hunter2';\nlet b;\n" });
  const written: string[] = [];
  const m = new Map<string, string>();
  const storage: Storage = { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => (written.push(v), void m.set(k, v)), removeItem: (k) => void m.delete(k) };
  const app = new Controller(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;

  await settled(() => editor.dispatch({ selection: { anchor: 15, head: 24 } }));
  editor.contentDOM.dispatchEvent(new window.Event("copy", { bubbles: true, cancelable: true }) as unknown as Event);
  assert.equal(clips.list()[0], "'hunter2'");

  await settled(() => editor.dispatch({ selection: { anchor: 0, head: 5 } }));
  editor.contentDOM.dispatchEvent(new window.Event("copy", { bubbles: true, cancelable: true }) as unknown as Event);

  await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.length } }));
  editor.focus();
  const pressed = (k: string, code = k, more: KeyboardEventInit = {}) => {
    const e = new KeyboardEvent("keydown", { key: k, code, bubbles: true, cancelable: true, ...more });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    return e;
  };
  const key = pressed("V", "KeyV", { ctrlKey: true, shiftKey: true });
  await settled(() => editor.contentDOM.dispatchEvent(key));
  assert.ok(key.defaultPrevented);
  await until(() => !!view.root.querySelector("[role=menu]"));
  const menu = view.root.querySelector<HTMLElement>("[role=menu]")!;
  assert.equal(menu.getAttribute("aria-label"), "Paste from history");
  const items = () => [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  assert.deepEqual(items().map((i) => i.textContent), ["const", "'hunter2'"]);
  // The keyboard alone: End and Home reach the ends, and Esc puts the focus back in the editor.
  await settled(() => document.activeElement!.dispatchEvent(pressed("End")));
  assert.equal(document.activeElement, items()[1]);
  await settled(() => document.activeElement!.dispatchEvent(pressed("Home")));
  assert.equal(document.activeElement, items()[0]);
  await settled(() => document.activeElement!.dispatchEvent(pressed("Escape")));
  assert.equal(view.root.querySelector("[role=menu]"), null);
  assert.ok(editor.contentDOM.contains(document.activeElement), "the focus is back in the editor");

  await settled(() => editor.contentDOM.dispatchEvent(pressed("V", "KeyV", { ctrlKey: true, shiftKey: true })));
  await until(() => items().length === 2);
  const item = items()[1]!;
  assert.equal(item.textContent, "'hunter2'");
  await settled(() => item.click());
  assert.equal(editor.state.sliceDoc(), "const secret = 'hunter2';\nlet b;\n'hunter2'");
  assert.ok(!written.some((v) => v.includes("hunter2")), "copied text is not stored");
});
