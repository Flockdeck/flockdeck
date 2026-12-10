// The editor's own rules, apart from the page.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { eolOf, newEndings } from "../src/editor/CodeEditor.tsx";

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
