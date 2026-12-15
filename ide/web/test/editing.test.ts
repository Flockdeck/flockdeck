// The code editor's own keys: carets, occurrences and folding.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorSelection, EditorState, type Extension } from "@codemirror/state";
import { codeFolding, ensureSyntaxTree, foldable, foldedRanges } from "@codemirror/language";
import { javascript } from "@codemirror/lang-javascript";
import { indentUnit } from "@codemirror/language";
import { redo, undo, history } from "@codemirror/commands";
import { serverFolding } from "../src/editor/lsp/folds.ts";
import { intelligence, type Intelligence } from "../src/editor/lsp/extension.ts";
import type { LSPFold, LSPPosition, LSPRange, LSPTextEdit } from "../../proto/ts/proto.ts";
import { EditorView } from "@codemirror/view";
import { addsCaret, carets, selectedOf, selectsColumn } from "../src/editor/carets.ts";
import { selectedText } from "../src/app/StatusBar.tsx";
import { editorCommands } from "../src/editor/CodeEditor.tsx";
import { editorKeys } from "../src/editor/keys.ts";
import { growing } from "../src/editor/grow.ts";
import { toggledCase } from "../src/editor/textops.ts";
import { headersAt } from "../src/editor/sticky.ts";
import { settled } from "./dom.ts";

function editor(t: { after(f: () => void): void }, doc: string, head = 0, more: Extension = []) {
  const state = EditorState.create({
    doc,
    selection: { anchor: head },
    extensions: [carets, growing, history(), codeFolding(), editorKeys(editorCommands, false), more],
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

test("Alt+G selects the word, then adds each next occurrence; Shift+Alt+G takes the newest out", (t) => {
  const view = editor(t, "foo bar foo baz foo", 1);
  assert.ok(press(view, "KeyG", { altKey: true }).defaultPrevented);
  assert.deepEqual(selected(view), [[0, 3]]);
  press(view, "KeyG", { altKey: true });
  press(view, "KeyG", { altKey: true });
  assert.deepEqual(selected(view), [[0, 3], [8, 11], [16, 19]]);
  assert.equal(view.state.selection.main.from, 16, "the occurrence added last is not the main one");
  press(view, "KeyG", { altKey: true, shiftKey: true });
  assert.deepEqual(selected(view), [[0, 3], [8, 11]]);
  press(view, "KeyG", { altKey: true, shiftKey: true });
  assert.deepEqual(selected(view), [[0, 3]]);
  assert.equal(press(view, "KeyG", { altKey: true, shiftKey: true }).defaultPrevented, false, "one range is left alone");
});

test("Ctrl+Alt+Shift+G selects every occurrence of the word at the caret, and AltGr types instead", (t) => {
  const view = editor(t, "foo bar foo baz foo", 9);
  press(view, "KeyG", { altKey: true, ctrlKey: true, shiftKey: true, altGraph: true });
  assert.deepEqual(selected(view), [[9, 9]], "AltGr was taken as Ctrl+Alt");
  press(view, "KeyG", { altKey: true, ctrlKey: true, shiftKey: true });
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

test("the status bar gives a selection's size: its characters, its lines, and its carets when there are more than one", () => {
  const doc = "one\ntwo\nthree";
  const at = (...ranges: [number, number][]) =>
    selectedOf(EditorState.create({ doc, extensions: carets, selection: EditorSelection.create(ranges.map(([a, h]) => EditorSelection.range(a, h))) }));
  assert.equal(at([2, 2]), undefined, "a single caret shows nothing more");
  assert.deepEqual(at([0, 6]), { chars: 6, lines: 2, carets: 1 });
  assert.equal(selectedText(at([0, 6])!), "6 chars, 2 lines");
  assert.equal(selectedText(at([0, 2])!), "2 chars");
  assert.equal(selectedText(at([0, 0], [4, 4], [8, 8])!), "3 carets");
  assert.equal(selectedText(at([0, 3], [4, 7])!), "2 carets, 6 chars");
});

const folded = (view: EditorView) => {
  const out: [number, number][] = [];
  foldedRanges(view.state).between(0, view.state.doc.length, (from, to) => void out.push([from, to]));
  return out;
};

test("Ctrl+- folds the block at the caret and Ctrl+= unfolds it; with Shift they fold and unfold every block", (t) => {
  const doc = "function a() {\n  one;\n}\nfunction b() {\n  two;\n}";
  const view = editor(t, doc, 20, javascript());
  assert.ok(press(view, "Minus", { ctrlKey: true }).defaultPrevented, "the browser zoomed out");
  assert.deepEqual(folded(view), [[14, 22]]);
  press(view, "Equal", { ctrlKey: true });
  assert.deepEqual(folded(view), []);
  press(view, "Minus", { ctrlKey: true, shiftKey: true });
  assert.deepEqual(folded(view), [[14, 22], [38, 46]]);
  press(view, "NumpadAdd", { ctrlKey: true, shiftKey: true });
  assert.deepEqual(folded(view), []);
});

test("the server's folds come first, follow typing, and one answered for an older text is dropped", async (t) => {
  const answers: ((folds: LSPFold[]) => void)[] = [];
  const ask = () => new Promise<LSPFold[]>((r) => answers.push(r));
  // Four lines; the syntax would fold nothing in plain text.
  const view = editor(t, "a\nb\nc\nd", 0, serverFolding(ask, 0));
  await settled();
  answers.shift()!([{ startLine: 0, endLine: 2 }]);
  await settled();
  const line = (n: number) => view.state.doc.line(n);
  assert.deepEqual(foldable(view.state, line(1).from, line(1).to), { from: 1, to: 5 });

  view.dispatch({ changes: { from: 0, insert: "x" } });
  assert.deepEqual(foldable(view.state, line(1).from, line(1).to), { from: 2, to: 6 }, "the fold did not move with the text");
  await settled();
  view.dispatch({ changes: { from: 0, insert: "y" } });
  answers.shift()!([]); // asked before the "y"
  await settled();
  assert.ok(foldable(view.state, line(1).from, line(1).to), "an answer about an older text was used");
});

/** A server whose formatting is answered by the test. */
function formatter() {
  const asked: { range: LSPRange | undefined; options: { tabSize: number; insertSpaces: boolean } }[] = [];
  const answers: ((edits: LSPTextEdit[]) => void)[] = [];
  const on = {
    format: (range: LSPRange | undefined, options: { tabSize: number; insertSpaces: boolean }) =>
      new Promise<LSPTextEdit[]>((r) => (asked.push({ range, options }), answers.push(r))),
    folds: async () => undefined,
  };
  return { asked, answers, extension: intelligence(() => on as Pick<Intelligence, "format" | "folds"> as Intelligence) };
}

const at = (line: number, character: number) => ({ line, character });
const ctrlAltL = { ctrlKey: true, altKey: true };

test("Ctrl+Alt+L formats the file as one change that one undo takes back, in the file's line endings", async (t) => {
  const f = formatter();
  const view = editor(t, "a  \r\nc", 0, [EditorState.lineSeparator.of("\r\n"), indentUnit.of("\t"), history(), f.extension]);
  view.dispatch({ changes: { from: 3, insert: "b" }, userEvent: "input.type" });
  assert.ok(press(view, "KeyL", ctrlAltL).defaultPrevented);
  assert.deepEqual(f.asked, [{ range: undefined, options: { tabSize: 4, insertSpaces: false } }]);
  // Last first, as a server may send them; the second makes two lines.
  f.answers[0]!([
    { range: { start: at(1, 0), end: at(1, 1) }, newText: "c\nd" },
    { range: { start: at(0, 1), end: at(0, 3) }, newText: " " },
  ]);
  await settled();
  assert.equal(view.state.sliceDoc(), "a b\r\nc\r\nd");
  undo(view);
  assert.equal(view.state.sliceDoc(), "a  b\r\nc", "one undo did not take back the whole format, and only it");
});

test("with a selection only it is formatted, and an answer for a text typed over since is dropped", async (t) => {
  const f = formatter();
  const view = editor(t, "one\ntwo\nthree", 0, [indentUnit.of("  "), f.extension]);
  view.dispatch({ selection: { anchor: 4, head: 7 } });
  press(view, "KeyL", ctrlAltL);
  assert.deepEqual(f.asked, [{ range: { start: at(1, 0), end: at(1, 3) }, options: { tabSize: 2, insertSpaces: true } }]);
  view.dispatch({ changes: { from: 0, insert: "x" } });
  f.answers[0]!([{ range: { start: at(1, 0), end: at(1, 3) }, newText: "TWO" }]);
  await settled();
  assert.equal(view.state.sliceDoc(), "xone\ntwo\nthree");
});

test("a read-only editor and one without a server are not formatted", (t) => {
  const f = formatter();
  const locked = editor(t, "a", 0, [EditorState.readOnly.of(true), f.extension]);
  assert.equal(press(locked, "KeyL", ctrlAltL).defaultPrevented, false);
  assert.equal(f.asked.length, 0);
  assert.equal(press(editor(t, "a"), "KeyL", ctrlAltL).defaultPrevented, false);
});

test("Ctrl+D duplicates the caret's line, or the selection after itself; one undo takes it back", (t) => {
  const view = editor(t, "one\ntwo", 1);
  assert.ok(press(view, "KeyD", { ctrlKey: true }).defaultPrevented);
  assert.equal(view.state.sliceDoc(), "one\none\ntwo");
  undo(view);
  view.dispatch({ selection: { anchor: 4, head: 7 } });
  press(view, "KeyD", { ctrlKey: true });
  assert.equal(view.state.sliceDoc(), "one\ntwotwo");
  assert.deepEqual(selected(view), [[7, 10]], "the copy is selected");
});

test("Ctrl+/ comments the lines and uncomments them; Ctrl+Shift+/ puts a block comment round the selection", (t) => {
  const view = editor(t, "a();\nb();", 0, javascript());
  view.dispatch({ selection: { anchor: 0, head: 9 } });
  assert.ok(press(view, "Slash", { ctrlKey: true }).defaultPrevented);
  assert.equal(view.state.sliceDoc(), "// a();\n// b();");
  press(view, "Slash", { ctrlKey: true });
  assert.equal(view.state.sliceDoc(), "a();\nb();");
  view.dispatch({ selection: { anchor: 0, head: 3 } });
  press(view, "Slash", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "/* a() */;\nb();");
  press(view, "Slash", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "a();\nb();");
});

test("Ctrl+Shift+J joins the next line on, or the selection's lines, and one undo takes it back", (t) => {
  const view = editor(t, "call(\n    a,\n    b\n)\n// one\n// two", 0, javascript());
  assert.ok(press(view, "KeyJ", { ctrlKey: true, shiftKey: true }).defaultPrevented);
  assert.equal(view.state.sliceDoc(), "call(a,\n    b\n)\n// one\n// two", "no space after an opening bracket");
  assert.equal(view.state.selection.main.head, 5, "the caret is where the lines met");
  view.dispatch({ selection: { anchor: 0, head: 15 } });
  press(view, "KeyJ", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "call(a, b)\n// one\n// two", "a space between words, none before a closing bracket");
  undo(view);
  assert.equal(view.state.sliceDoc(), "call(a,\n    b\n)\n// one\n// two");
  redo(view);
  view.dispatch({ selection: { anchor: 11 } });
  press(view, "KeyJ", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "call(a, b)\n// one two", "the second comment's slashes go");
  assert.equal(press(view, "KeyJ", { ctrlKey: true, shiftKey: true }).defaultPrevented, true);
  assert.equal(view.state.sliceDoc(), "call(a, b)\n// one two", "the last line has nothing to join");
});

test("Ctrl+Shift+U puts the word or the selection in upper case, and back in lower case", (t) => {
  const view = editor(t, "let fooBar = 1;", 6);
  assert.ok(press(view, "KeyU", { ctrlKey: true, shiftKey: true }).defaultPrevented);
  assert.equal(view.state.sliceDoc(), "let FOOBAR = 1;");
  assert.deepEqual(selected(view), [[4, 10]], "the word stays selected");
  press(view, "KeyU", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "let foobar = 1;");
  assert.equal(toggledCase("MiXed"), "MIXED");
  assert.equal(toggledCase("NAME_2"), "name_2");
});

test("on a Mac, Ctrl+Shift+J joins lines and Cmd+Option+/ comments a block", (t) => {
  const state = EditorState.create({ doc: "a\nb", extensions: [javascript(), editorKeys(editorCommands, true)] });
  const view = new EditorView({ state, parent: document.body });
  t.after(() => view.destroy());
  press(view, "KeyJ", { ctrlKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "a b");
  view.dispatch({ selection: { anchor: 0, head: 3 } });
  press(view, "Slash", { metaKey: true, altKey: true });
  assert.equal(view.state.sliceDoc(), "/* a b */");
});

test("Alt+Shift+Up and Down move the caret's line", (t) => {
  const view = editor(t, "a\nb\nc", 2);
  press(view, "ArrowUp", { altKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "b\na\nc");
  press(view, "ArrowDown", { altKey: true, shiftKey: true });
  press(view, "ArrowDown", { altKey: true, shiftKey: true });
  assert.equal(view.state.sliceDoc(), "a\nc\nb");
});

test("extend selection takes the word, what the brackets hold, then the brackets; shrink goes back step by step", (t) => {
  const doc = "f(alpha, beta);";
  const view = editor(t, doc, 4, javascript());
  const grow = () => press(view, "ArrowRight", { altKey: true, shiftKey: true });
  const text = () => view.state.sliceDoc(view.state.selection.main.from, view.state.selection.main.to);
  grow();
  assert.equal(text(), "alpha");
  grow();
  assert.equal(text(), "alpha, beta");
  grow();
  assert.equal(text(), "(alpha, beta)");
  press(view, "ArrowLeft", { altKey: true, shiftKey: true });
  assert.equal(text(), "alpha, beta");
  press(view, "ArrowLeft", { altKey: true, shiftKey: true });
  assert.equal(text(), "alpha");
  view.dispatch({ selection: { anchor: 10 } });
  assert.ok(!press(view, "ArrowLeft", { altKey: true, shiftKey: true }).defaultPrevented, "moving the caret forgets the steps");
});

test("with a language server, extend selection takes the server's pieces, and the syntax tree's when it has none", async (t) => {
  const asked: LSPPosition[] = [];
  let pieces: LSPRange[] | undefined = [
    { start: at(0, 2), end: at(0, 7) }, // alpha
    { start: at(0, 2), end: at(0, 7) }, // the same: passed over
    { start: at(0, 0), end: at(0, 14) }, // f(alpha, beta)
  ];
  const on = { selectionRanges: async (p: LSPPosition) => (asked.push(p), pieces), folds: async () => undefined, hints: async () => undefined };
  const view = editor(t, "f(alpha, beta);", 4, [javascript(), intelligence(() => on as Pick<Intelligence, "selectionRanges" | "folds" | "hints"> as Intelligence)]);
  const grow = async () => (press(view, "ArrowRight", { altKey: true, shiftKey: true }), await settled());
  const text = () => view.state.sliceDoc(view.state.selection.main.from, view.state.selection.main.to);
  await grow();
  assert.equal(text(), "alpha");
  await grow();
  assert.equal(text(), "f(alpha, beta)", "not the syntax tree's \"alpha, beta\"");
  assert.deepEqual(asked, [at(0, 4), at(0, 2)], "asked about the selection's start");
  press(view, "ArrowLeft", { altKey: true, shiftKey: true });
  assert.equal(text(), "alpha", "shrink goes back");
  pieces = undefined;
  await grow();
  assert.equal(text(), "alpha, beta", "without the server's, the syntax tree's");
});

test("the sticky lines are the first lines of the blocks still open at the top, innermost kept", () => {
  const doc = ["class A {", "  m() {", "    if (x) {", "      a();", "    }", "    b();", "  }", "}"].join("\n");
  const state = EditorState.create({ doc, extensions: [javascript()] });
  // The parser stops when its time is up; a slow run would leave blocks out.
  ensureSyntaxTree(state, state.doc.length, 5000);
  assert.deepEqual(headersAt(state, 4), [1, 2, 3]);
  assert.deepEqual(headersAt(state, 6), [1, 2], "the if block has closed");
  assert.deepEqual(headersAt(state, 4, 2), [2, 3]);
  assert.deepEqual(headersAt(state, 1), []);
});
