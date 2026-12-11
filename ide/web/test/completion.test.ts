// Completion from a language server, in a browser DOM for the editor view.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { CompletionContext, type Completion } from "@codemirror/autocomplete";
import { completionSource, type Intelligence } from "../src/editor/lsp/extension.ts";
import type { LSPCompletion, LSPPosition } from "../../proto/ts/proto.ts";
import { window } from "./dom.ts";

after(() => window.happyDOM.close());

test("completion offers the server's labels and writes each one's text", async () => {
  const asked: LSPPosition[] = [];
  const answer: LSPCompletion = {
    items: [
      { label: "Println", detail: "func(a ...any)", text: "Println" },
      { label: "Print", text: "fmt.Print", edit: { range: { start: { line: 1, character: 0 }, end: { line: 1, character: 2 } }, newText: "fmt.Print" } },
    ],
    incomplete: false,
  };
  const on = { complete: async (at: LSPPosition) => (asked.push(at), answer) } as unknown as Intelligence;
  const source = completionSource(() => on);
  const doc = "x\r\nPr";
  const state = EditorState.create({ doc, extensions: EditorState.lineSeparator.of("\r\n") });
  const end = state.doc.length;

  const r = (await source(new CompletionContext(state, end, false)))!;
  assert.deepEqual(asked, [{ line: 1, character: 2 }]);
  assert.equal(r.from, end - 2);
  assert.deepEqual(r.options.map((o) => [o.label, o.detail]), [["Println", "func(a ...any)"], ["Print", undefined]]);
  assert.ok(r.validFor, "filtered as the word grows");

  const view = new EditorView({ state, parent: document.body });
  const write = (o: Completion) => {
    view.setState(state);
    if (typeof o.apply === "string") view.dispatch({ changes: { from: r.from, to: end, insert: o.apply } });
    else o.apply!(view, o, r.from, end);
    return view.state.sliceDoc();
  };
  assert.equal(write(r.options[0]!), "x\r\nPrintln");
  assert.equal(write(r.options[1]!), "x\r\nfmt.Print");
  view.destroy();

  // Nothing typed and not asked for: the server is not asked.
  const blank = EditorState.create({ doc: "a " });
  assert.equal(await source(new CompletionContext(blank, 2, false)), null);
  assert.equal(asked.length, 1);
  // After a dot it is.
  const dot = EditorState.create({ doc: "fmt." });
  assert.equal((await source(new CompletionContext(dot, 4, false)))!.from, 4);
});

test("an item with documentation shows it beside the list, as plain text", async () => {
  const answer: LSPCompletion = {
    items: [
      { label: "Println", text: "Println", doc: "Println formats using the `default` [formats](https://pkg.go.dev/fmt)." },
      { label: "Print", text: "Print" },
    ],
    incomplete: false,
  };
  const on = { complete: async () => answer } as unknown as Intelligence;
  const state = EditorState.create({ doc: "Pr" });
  const r = (await completionSource(() => on)(new CompletionContext(state, 2, false)))!;
  const info = r.options[0]!.info as (c: Completion) => HTMLElement;
  const dom = info(r.options[0]!);
  assert.ok(dom.classList.contains("lsp-completion-doc"));
  assert.equal(dom.textContent, "Println formats using the default formats.");
  assert.equal(r.options[1]!.info, undefined, "no documentation, no card");
});
