// Going from code to code with the language server: implementations, the
// type's definition, the call and type hierarchies a level at a time, and
// quick documentation at the caret.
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
import { ResultsDock } from "../src/editor/lsp/Results.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const main = Array.from({ length: 12 }, (_, i) => `func f${i}() {}`).join("\n");

async function setUp(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "main.go": main });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h("div", {}, h(FileTab, { tab: { kind: "file", path: "main.go", checkout: "" } }), h(ResultsDock, {}))));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  // Ctrl+Alt with a key, with the caret on a line.
  const press = async (code: string, line: number, shift = false) => {
    await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.line(line).from + 6 } }));
    const e = new KeyboardEvent("keydown", { code, key: code.slice(3).toLowerCase(), ctrlKey: true, altKey: true, shiftKey: shift, bubbles: true, cancelable: true });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    await settled(() => editor.contentDOM.dispatchEvent(e));
  };
  return { app, host, view, editor, press };
}

test("Ctrl+Alt+B lists the implementations, and Ctrl+Alt+Shift+B goes to the type's definition", { timeout: 20000 }, async (t) => {
  const { app, view, press } = await setUp(t);
  const opened: unknown[] = [];
  const realOpen = app.open.bind(app);
  app.open = ((tab: Parameters<Controller["open"]>[0]) => (opened.push(tab), realOpen(tab))) as typeof app.open;
  await press("KeyB", 1);
  await until(() => app.state.dockView === "usages" && app.desk.lsp.store.get().usages?.kind === "implementations");
  await until(() => view.root.querySelector(".lsp-results")?.textContent?.includes("2 implementations in 1 file") ?? false);
  await press("KeyB", 1, true);
  await until(() => opened.length === 1);
  assert.deepEqual(opened[0], { kind: "file", path: "main.go", checkout: "", line: 3, col: 1 });
});

test("Ctrl+Alt+H shows the callers, each opened a level at a time, and switches to the callees", { timeout: 20000 }, async (t) => {
  const { app, host, view, press } = await setUp(t);
  await press("KeyH", 3);
  await until(() => app.state.dockView === "hierarchy" && !!view.root.querySelector(".hierarchy"));
  const names = () => [...view.root.querySelectorAll(".hierarchy .lsp-row span:first-child")].map((s) => s.textContent);
  assert.match(view.root.querySelector(".hierarchy-head")!.textContent!, /Callers of f2/);
  assert.deepEqual(names(), ["callers f3"]);
  // From the keyboard: the row is the one Tab stop, and Right opens it.
  const row = view.root.querySelector<HTMLButtonElement>(".hierarchy-item")!;
  assert.equal(row.getAttribute("tabindex"), "0");
  assert.equal(row.getAttribute("aria-expanded"), "false");
  await settled(() => row.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true, cancelable: true })));
  await until(() => names().length === 2);
  assert.equal(row.getAttribute("aria-expanded"), "true");
  assert.deepEqual(names(), ["callers f3", "callers f4"]);
  const asked = host.calls.filter((c) => c.method === "lsp.hierarchy").map((c) => [(c.params as { line: number }).line, (c.params as { kind: string }).kind]);
  assert.deepEqual(asked, [[2, "callers"], [3, "callers"]]);
  const callees = [...view.root.querySelectorAll<HTMLButtonElement>(".hierarchy-head button")].find((b) => b.textContent === "Callees")!;
  await settled(() => callees.click());
  await until(() => names()[0] === "callees f3");
  await press("KeyH", 6, true);
  await until(() => /Supertypes of f5/.test(view.root.querySelector(".hierarchy-head")!.textContent!));
});

test("Ctrl+Alt+Q shows the documentation at the caret until it moves", { timeout: 20000 }, async (t) => {
  const { view, editor, press } = await setUp(t);
  await press("KeyQ", 2);
  await until(() => !!view.root.querySelector(".cm-tooltip.lsp-card"));
  assert.equal(view.root.querySelector(".cm-tooltip.lsp-card pre")!.textContent, "const oops: never");
  await settled(() => editor.dispatch({ selection: { anchor: 0 } }));
  assert.equal(view.root.querySelector(".cm-tooltip.lsp-card"), null);
});
