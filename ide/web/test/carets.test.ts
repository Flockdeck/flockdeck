// More than one caret in the code editor, and the keys that make them.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { addsCaret, allOccurrences, carets, dropOccurrence, nextOccurrence, selectsColumn } from "../src/editor/carets.ts";
import { editorKeys } from "../src/editor/keys.ts";
import { window } from "./dom.ts";

after(() => window.happyDOM.close());

function editor(t: { after(f: () => void): void }, doc: string, head = 0) {
  const state = EditorState.create({
    doc,
    selection: { anchor: head },
    extensions: [carets, editorKeys({ nextOccurrence, dropOccurrence, allOccurrences }, false)],
  });
  const view = new EditorView({ state, parent: document.body });
  t.after(() => view.destroy());
  return view;
}

const press = (view: EditorView, code: string, mods: Partial<KeyboardEventInit> & { altGraph?: boolean } = {}) => {
  const e = new KeyboardEvent("keydown", { code, key: code.replace(/^Key/, "").toLowerCase(), bubbles: true, cancelable: true, ...mods });
  // As a browser reports it: happy-dom has AltGraph for every Alt.
  Object.defineProperty(e, "getModifierState", { value: (k: string) => k === "AltGraph" && !!mods.altGraph });
  view.contentDOM.dispatchEvent(e);
  return e;
};

const selected = (view: EditorView) => view.state.selection.ranges.map((r) => [r.from, r.to]);

test("Alt+J selects the word, then adds each next occurrence; Shift+Alt+J takes the newest out", (t) => {
  const view = editor(t, "foo bar foo baz foo", 1);
  assert.ok(press(view, "KeyJ", { altKey: true }).defaultPrevented);
  assert.deepEqual(selected(view), [[0, 3]]);
  press(view, "KeyJ", { altKey: true });
  press(view, "KeyJ", { altKey: true });
  assert.deepEqual(selected(view), [[0, 3], [8, 11], [16, 19]]);
  assert.equal(view.state.selection.main.from, 16, "the occurrence added last is not the main one");
  press(view, "KeyJ", { altKey: true, shiftKey: true });
  assert.deepEqual(selected(view), [[0, 3], [8, 11]]);
  press(view, "KeyJ", { altKey: true, shiftKey: true });
  assert.deepEqual(selected(view), [[0, 3]]);
  assert.equal(press(view, "KeyJ", { altKey: true, shiftKey: true }).defaultPrevented, false, "one range is left alone");
});

test("Ctrl+Alt+Shift+J selects every occurrence of the word at the caret, and AltGr types instead", (t) => {
  const view = editor(t, "foo bar foo baz foo", 9);
  press(view, "KeyJ", { altKey: true, ctrlKey: true, shiftKey: true, altGraph: true });
  assert.deepEqual(selected(view), [[9, 9]], "AltGr was taken as Ctrl+Alt");
  press(view, "KeyJ", { altKey: true, ctrlKey: true, shiftKey: true });
  assert.deepEqual(selected(view), [[0, 3], [8, 11], [16, 19]]);
  assert.equal(view.state.selection.main.from, 8, "the caret's own occurrence is the main one");
});

test("Alt+click adds a caret and Ctrl+click does not; Alt+Shift+drag and a middle drag select a column", () => {
  const mouse = (m: Partial<MouseEvent>) => ({ altKey: false, shiftKey: false, ctrlKey: false, metaKey: false, button: 0, ...m });
  assert.equal(addsCaret(mouse({ altKey: true })), true);
  assert.equal(addsCaret(mouse({ ctrlKey: true })), false, "Ctrl+click goes to the definition");
  assert.equal(addsCaret(mouse({ altKey: true, shiftKey: true })), false);
  assert.equal(selectsColumn(mouse({ altKey: true, shiftKey: true })), true);
  assert.equal(selectsColumn(mouse({ button: 1 })), true);
  assert.equal(selectsColumn(mouse({ altKey: true })), false, "an Alt drag selects a column instead of adding carets");
});
