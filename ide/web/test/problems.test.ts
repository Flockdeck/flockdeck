// The Problems view: the checkout's problems by file, the severities shown
// picked, a click going to the line, F2 and Shift+F2 stepping through a
// file's problems, and Alt+6 showing and hiding it.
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
import { maxProblemsShown, problemGroups } from "../src/editor/lsp/model.ts";
import { actionFor } from "../src/app/shortcuts.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { LSPDiagnostic } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const problem = (line: number, severity: number, message: string): LSPDiagnostic => ({ range: { start: { line, character: 2 }, end: { line, character: 6 } }, severity, message });

async function setUp(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "b.ts": "let a = 1;\nlet oops = 2;\nlet c = 3;\nlet oops2 = 4;\n", "a.ts": "x" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const tell = (path: string, diagnostics: LSPDiagnostic[]) => host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path, diagnostics });
  return { app, host, p, tell };
}

test("problems are listed by file, with the severities shown picked, and a click goes to the line", { timeout: 20000 }, async (t) => {
  const { app, tell } = await setUp(t);
  tell("b.ts", [problem(3, 2, "unused"), problem(1, 1, "oops is not defined"), problem(2, 3, "could be const")]);
  tell("a.ts", [problem(0, 1, "broken\nmore detail")]);
  app.showDock("problems");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll(".problems li")].map((li) => li.querySelector("button")!.textContent!.replace(/\s+/g, " ").trim());
  await until(() => rows().length === 5);
  assert.deepEqual(rows(), ["▾ a.ts 1 problem", "●error: broken1:3", "▾ b.ts 2 problems", "●error: oops is not defined2:3", "▲warning: unused4:3"]);
  const boxes = [...view.root.querySelectorAll<HTMLInputElement>(".problems-filters input")];
  assert.deepEqual(boxes.map((b) => b.parentElement!.textContent!.trim()), ["Errors 2", "Warnings 1", "Information 1"]);
  await settled(() => boxes[0]!.click());
  await settled(() => boxes[2]!.click());
  assert.deepEqual(rows(), ["▾ b.ts 2 problems", "inote: could be const3:3", "▲warning: unused4:3"]);
  // One Tab stop; Left closes a file, Right opens it, and Down goes to its first problem.
  const file = view.root.querySelector<HTMLButtonElement>(".problems-file")!;
  const key = (el: Element, k: string) => settled(() => el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  assert.equal(view.root.querySelectorAll(".problems [tabindex='0']").length, 1);
  file.focus();
  await key(file, "ArrowLeft");
  assert.deepEqual(rows(), ["▸ b.ts 2 problems"]);
  await key(file, "ArrowRight");
  assert.equal(rows().length, 3);
  await key(file, "ArrowDown");
  assert.ok(document.activeElement === view.root.querySelector(".problems .lsp-row"), "Down did not go to the first problem");
  await key(document.activeElement!, "ArrowLeft");
  assert.ok(document.activeElement === file, "Left on a problem goes to its file");
  const opened: unknown[] = [];
  const realOpen = app.open.bind(app);
  app.open = ((tab: Parameters<Controller["open"]>[0]) => (opened.push(tab), realOpen(tab))) as typeof app.open;
  await settled(() => view.root.querySelectorAll<HTMLButtonElement>(".problems .lsp-row")[0]!.click());
  assert.deepEqual(opened[0], { kind: "file", path: "b.ts", checkout: "", line: 3, col: 3 });
});

test("F2 and Shift+F2 step through the file's errors and warnings, round from the end", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "b.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".lsp-error"));
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  const line = () => editor.state.doc.lineAt(editor.state.selection.main.head).number;
  const press = async (shift: boolean) => {
    const e = new KeyboardEvent("keydown", { code: "F2", key: "F2", shiftKey: shift, bubbles: true, cancelable: true });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    await settled(() => editor.contentDOM.dispatchEvent(e));
  };
  await press(false);
  assert.equal(line(), 2);
  await press(false);
  assert.equal(line(), 4);
  await press(false);
  assert.equal(line(), 2);
  await press(true);
  assert.equal(line(), 4);
});

test("Alt+6 is Problems, also from a terminal, and Cmd+Option+6 on a Mac", () => {
  const key = { code: "Digit6", key: "6", altKey: true, ctrlKey: false, metaKey: false, shiftKey: false };
  assert.deepEqual(actionFor(key, "terminal", false), { type: "problems" });
  assert.deepEqual(actionFor({ ...key, metaKey: true }, "other", true), { type: "problems" });
});

test("the list stops at its limit, while the counts are of every problem", () => {
  const many = Array.from({ length: maxProblemsShown + 5 }, (_, i) => problem(i, 1, `p${i}`));
  const ref = { projectId: "p", checkout: "", path: "a.ts" };
  const { groups, counts, cut } = problemGroups({ k: { ref, language: "typescript", list: [...many, problem(0, 4, "a hint")] } }, "p", "", new Set(["errors"]));
  assert.equal(groups[0]!.list.length, maxProblemsShown);
  assert.equal(cut, true);
  assert.deepEqual(counts, { errors: maxProblemsShown + 5, warnings: 0, info: 1 });
});
