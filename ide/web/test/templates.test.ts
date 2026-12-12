// Live templates: Tab after an abbreviation writes the template, with its
// fields; the person's own come from the host and are added in Settings.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { TemplatesSettings } from "../src/templates/TemplatesSettings.tsx";
import { templateFor } from "../src/templates/model.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function setUp(t: { after(f: () => unknown): void }, role: "owner" | "watch" = "owner") {
  const host = new FakeHost();
  host.role = role;
  host.addProject("orchard", "/work/orchard", { "main.go": "package main\n\nfunc f() {\n\t\n}", "a.test.ts": "" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { app, host };
}

async function editorOf(t: { after(f: () => unknown): void }, app: Controller, path: string) {
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path, checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  const type = (text: string) => settled(() => editor.dispatch(editor.state.replaceSelection(text)));
  const tab = async (shift = false) => {
    const e = new KeyboardEvent("keydown", { code: "Tab", key: "Tab", shiftKey: shift, bubbles: true, cancelable: true });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    await settled(() => editor.contentDOM.dispatchEvent(e));
  };
  const selected = () => editor.state.sliceDoc(editor.state.selection.main.from, editor.state.selection.main.to);
  return { editor, type, tab, selected };
}

test("Tab after iferr writes it in a Go file, and Tab moves on from its field", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  const { editor, type, tab, selected } = await editorOf(t, app, "main.go");
  await settled(() => editor.dispatch({ selection: { anchor: 26 } }));
  await type("x.iferr");
  await tab();
  assert.doesNotMatch(editor.state.doc.toString(), /if err/, "a template was written after a dot");
  await settled(() => editor.dispatch({ changes: { from: 0, to: editor.state.doc.length, insert: "package main\n\nfunc f() {\n\t\n}" }, selection: { anchor: 26 } }));
  await type("iferr");
  await tab();
  assert.equal(editor.state.doc.toString(), "package main\n\nfunc f() {\n\tif err != nil {\n\t\treturn err\n\t}\n\t\n}");
  assert.equal(selected(), "err");
  await type("fmt.Errorf(\"x: %w\", err)");
  await tab();
  assert.equal(editor.state.doc.lineAt(editor.state.selection.main.head).number, 7);
});

test("an abbreviation writes the template of the file's language", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  const { editor, type, tab, selected } = await editorOf(t, app, "a.test.ts");
  await type("test");
  await tab();
  assert.match(editor.state.doc.toString(), /^test\("does something", \(\) => \{\n\s+\n\}\);$/);
  assert.equal(selected(), "does something");
});

test("a template added in Settings is kept on the host and comes before the editor's own", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  const page = await mount(h(App.Provider, { value: app }, h(TemplatesSettings, {})));
  t.after(() => page.unmount());
  const button = (text: string) => [...page.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!;
  button("New template").focus();
  await settled(() => button("New template").click());
  const field = (label: string) => page.root.querySelector<HTMLInputElement>(`#${[...page.root.querySelectorAll("label")].find((l) => l.textContent === label)!.getAttribute("for")!.replace(/:/g, "\\:")}`)!;
  assert.ok(document.activeElement === field("Abbreviation"), "the form did not take the focus");
  const fill = (label: string, value: string) => settled(() => {
    field(label).value = value;
    field(label).dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await fill("Abbreviation", "a b");
  await fill("Template", "x");
  await settled(() => button("Save template").click());
  await until(() => !!page.root.querySelector("[role=alert]"));
  assert.match(page.root.querySelector("[role=alert]")!.textContent!, /^An abbreviation is/);
  await fill("Abbreviation", "iferr");
  await fill("Language", "go");
  await fill("Template", "if err != nil {\n\tpanic(${1:err})\n}");
  await settled(() => button("Save template").click());
  await until(() => host.templates.length === 1);
  assert.deepEqual(host.templates, [{ abbr: "iferr", language: "go", body: "if err != nil {\n\tpanic(${1:err})\n}" }]);
  await until(() => app.desk.templates.store.get().mine.length === 1 && !!page.root.querySelector("table code"));
  await until(() => document.activeElement === button("New template"));
  // Removed, the focus goes back to New template, and the removal is said.
  await settled(() => button("Delete").click());
  await until(() => document.activeElement === button("New template"));
  assert.equal(page.root.querySelector("[role=status]")!.textContent, "Deleted iferr.");
  await settled(() => app.desk.templates.save([{ abbr: "iferr", language: "go", body: "if err != nil {\n\tpanic(${1:err})\n}" }]));
  const { editor, type, tab } = await editorOf(t, app, "main.go");
  await settled(() => editor.dispatch({ selection: { anchor: 26 } }));
  await type("iferr");
  await tab();
  assert.match(editor.state.doc.toString(), /panic\(err\)/);
});

test("which template an abbreviation writes", () => {
  const mine = [{ abbr: "test", body: "every" }, { abbr: "test", language: "go", body: "mine" }];
  assert.equal(templateFor("test", "a_test.go", mine)?.body, "mine");
  assert.equal(templateFor("test", "a.py", mine)?.body, "every");
  assert.match(templateFor("test", "a.go", [])!.body, /^func Test/);
  assert.equal(templateFor("iferr", "a.ts", []), undefined);
  assert.equal(templateFor("main", "README.md", []), undefined);
});

test("a watching window reads no templates", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t, "watch");
  assert.equal(host.calls.some((c) => c.method === "templates.list"), false);
  assert.deepEqual(app.desk.templates.store.get().mine, []);
});
