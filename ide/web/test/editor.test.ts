// The editor's own rules, apart from the page.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState, type Extension } from "@codemirror/state";
import { newEndings } from "../src/editor/buffertext.ts";
import { eolOf } from "../src/app/text.ts";
import { indentOf } from "../src/editor/indent.ts";
import { loadSyntax, syntax, syntaxOf } from "../src/editor/syntax.ts";

test("text that comes back with other line endings gets a new editor state", () => {
  assert.equal(eolOf("a\r\nb\r\n"), "\r\n");
  assert.equal(eolOf("a\nb\n"), "\n");
  assert.equal(eolOf("one line"), "\n");
  const lf = EditorState.create({ doc: "a\nb\n", extensions: EditorState.lineSeparator.of("\n") });
  assert.equal(newEndings(lf, "a\nc\n"), false);
  assert.equal(newEndings(lf, "a\r\nb\r\n"), true);
  // Kept in one state, the \r would stay in each line.
  const kept = lf.update({ changes: { from: 0, to: lf.doc.length, insert: lf.toText("a\r\nb\r\n") } }).state;
  assert.equal(kept.doc.line(1).text, "a\r");
});

test("a language loads when its first file opens, and the next file of its kind has it at once", async () => {
  let state = EditorState.create({ extensions: syntaxOf("a.go") });
  assert.deepEqual(syntax.get(state), [], "go was there before any go file opened");
  const applied = await new Promise<Extension>((done) => loadSyntax("a.go", () => state, done));
  state = state.update({ effects: syntax.reconfigure(applied) }).state;
  const next = EditorState.create({ extensions: syntaxOf("b.go") });
  assert.ok(syntax.get(next) === applied);
  // A state that has it already is not given it again, and a kind with no language is never given one.
  let calls = 0;
  loadSyntax("b.go", () => next, () => calls++);
  loadSyntax("notes.txt", () => next, () => calls++);
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(calls, 0);
});

test("a file indents as it already does, and one with no indent yet as its kind is written", () => {
  assert.equal(indentOf("a\n\tb\n", "x.ts"), "\t");
  assert.equal(indentOf("a\n  b\n    c\n", "x.ts"), "  ");
  // A comment's star lines and a lone space are not the indent.
  assert.equal(indentOf("/**\n * doc\n */\nf(\n    x)\n", "x.ts"), "    ");
  assert.equal(indentOf("package a\n", "x.ts"), "    ");
  // gofmt and make want tabs.
  assert.equal(indentOf("package a\n", "a.go"), "\t");
  assert.equal(indentOf("", "lib/Makefile"), "\t");
  assert.equal(indentOf("all:\n", "rules.mk"), "\t");
});
