// Surround with: the templates that take the selection, what each writes,
// and the menu Alt+Shift+T opens.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorSelection, EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { indentUnit } from "@codemirror/language";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { surround, surroundFor, surroundTemplates, type SurroundTemplate } from "../src/templates/surround.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const named = (label: string, language?: string): SurroundTemplate => surroundTemplates.find((t) => t.label === label && t.language === language)!;

function run(doc: string, from: number, to: number, t: SurroundTemplate, unit = "\t") {
  const view = new EditorView({ state: EditorState.create({ doc, selection: EditorSelection.single(from, to), extensions: [indentUnit.of(unit)] }), parent: document.body });
  try {
    surround(view, t);
    return { text: view.state.sliceDoc(), selected: view.state.sliceDoc(view.state.selection.main.from, view.state.selection.main.to) };
  } finally {
    view.destroy();
  }
}

test("a file gets its language's templates, then brackets and quotes", () => {
  assert.deepEqual(surroundFor("main.go").map((t) => t.label), ["if", "for", "{ }", "( )", "[ ]", '" "', "' '", "` `"]);
  assert.deepEqual(surroundFor("a.py").map((t) => t.label).slice(0, 4), ["if", "for", "try / except", "with"]);
  assert.deepEqual(surroundFor("notes.txt").map((t) => t.label), ["( )", "[ ]", '" "', "' '", "` `"]);
});

test("a statement takes the lines selected, keeps their indent, and leaves the first field selected", () => {
  const doc = "func f() {\n\ta()\n\tif x {\n\t\tb()\n\t}\n}\n";
  const got = run(doc, 12, 33, named("if", "go"));
  assert.equal(got.text, "func f() {\n\tif cond {\n\t\ta()\n\t\tif x {\n\t\t\tb()\n\t\t}\n\t}\n}\n");
  assert.equal(got.selected, "cond");
  const py = run("def f():\n    a()\n", 13, 13, named("try / except", "python"), "    ");
  assert.equal(py.text, "def f():\n    try:\n        a()\n    except Exception:\n        \n", "with nothing selected it is the caret's line");
});

test("brackets and quotes go round the text selected, and its braces stay text", () => {
  assert.equal(run("x = a + b", 4, 9, named("( )")).text, "x = (a + b)");
  assert.equal(run("say ${name}", 4, 11, named("` `")).text, "say `${name}`");
  assert.equal(run("  value", 0, 0, named('" "')).text, '  "value"', "with nothing selected, the line's text");
});

test("Alt+Shift+T opens the file's templates at the caret, and the one chosen is written", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "go();\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 0, head: 5 } }));
  const key = new KeyboardEvent("keydown", { code: "KeyT", key: "T", altKey: true, shiftKey: true, bubbles: true, cancelable: true });
  Object.defineProperty(key, "getModifierState", { value: () => false });
  await settled(() => editor.contentDOM.dispatchEvent(key));
  assert.ok(key.defaultPrevented);
  await until(() => !!view.root.querySelector("[role=menu]"));
  const items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  assert.deepEqual(items.map((i) => i.textContent).slice(0, 4), ["if", "for", "try / catch", "{ }"]);
  await settled(() => items[2]!.click());
  assert.equal(editor.state.sliceDoc(), "try {\n    go();\n} catch (e) {\n    \n}\n", "in the file's indent");
});
