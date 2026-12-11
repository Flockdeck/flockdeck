// A file's editor in the window: its settings and what it asks the language server.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { EditorView } from "@codemirror/view";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fileKey } from "../src/files/buffers.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function open(t: { after(f: () => unknown): void }, files: Record<string, string>, path: string) {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path, checkout: "" } }), h(Dialogs, {})));
  t.after(() => view.unmount());
  // The editor's code loads the first time a file opens.
  await until(() => !!view.root.querySelector(".cm-editor"));
  return { app, host, view };
}

test("the fold markers beside the line numbers follow the setting", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "function a() {\n  one;\n}\n" }, "a.ts");
  assert.ok(view.root.querySelector(".cm-foldGutter"), "no fold markers by default");
  await settled(() => app.saveSettings({ editor: { foldGutter: false } }));
  assert.equal(view.root.querySelector(".cm-foldGutter"), null, "the fold markers stayed after they were turned off");
});

test("Reformat code makes the server's edits in the buffer and leaves it unsaved", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let a = 1;   \nlet b = 2;\n" }, "a.ts");
  const content = view.root.querySelector<HTMLElement>(".cm-content")!;
  const ctrlAltL = new KeyboardEvent("keydown", { code: "KeyL", key: "l", ctrlKey: true, altKey: true, bubbles: true, cancelable: true });
  // As a browser reports it: happy-dom has AltGraph for every Alt.
  Object.defineProperty(ctrlAltL, "getModifierState", { value: () => false });
  await settled(() => content.dispatchEvent(ctrlAltL));
  const b = app.buffers.get(fileKey(app.fileRef({ path: "a.ts", checkout: "" })))!;
  assert.equal(b.text, "let a = 1;\nlet b = 2;\n");
  assert.equal(b.saved, "let a = 1;   \nlet b = 2;\n", "the format was saved");
});

const key = (init: KeyboardEventInit) => {
  const e = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(e, "getModifierState", { value: () => false });
  return e;
};
const button = (root: HTMLElement, text: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === text)!;

test("Shift+F6 renames after a preview of every file it changes, and saves them", { timeout: 20000 }, async (t) => {
  const { app, host, view } = await open(t, { "a.ts": "let oops = 1;\n", "b.ts": "oops();\n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 5 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "F6", code: "F6", shiftKey: true })));
  await until(() => !!view.root.querySelector("[role=dialog] input"));
  const input = view.root.querySelector<HTMLInputElement>("[role=dialog] input")!;
  assert.equal(input.value, "oops", "the name the server says a rename changes");
  input.value = "fine";
  await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
  await settled(() => button(view.root, "Rename").click());
  await until(() => view.root.querySelector("[role=dialog] h2")?.textContent === "Rename to fine");
  const dialog = view.root.querySelector<HTMLElement>("[role=dialog]")!;
  assert.match(dialog.textContent ?? "", /2 changes in 2 files\./);
  assert.deepEqual([...dialog.querySelectorAll(".replace-file > b")].map((b) => b.textContent), ["a.ts", "b.ts"]);
  assert.equal(host.files.get(app.state.projectId!)!.get("b.ts")!.text, "oops();\n", "nothing changes before the preview is accepted");
  await settled(() => button(dialog, "Rename").click());
  await until(() => !view.root.querySelector("[role=dialog]"));
  const disk = host.files.get(app.state.projectId!)!;
  assert.equal(disk.get("a.ts")!.text, "let fine = 1;\n");
  assert.equal(disk.get("b.ts")!.text, "fine();\n");
  assert.equal(app.state.toast?.text, "Renamed in 2 files and saved.");
});

test("a rename where there is nothing to rename says so and asks nothing", { timeout: 20000 }, async (t) => {
  const { app, view } = await open(t, { "a.ts": "let oops = 1;   \n" }, "a.ts");
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: 15 } }));
  await settled(() => view.root.querySelector<HTMLElement>(".cm-content")!.dispatchEvent(key({ key: "F6", code: "F6", shiftKey: true })));
  await settled();
  assert.equal(view.root.querySelector("[role=dialog]"), null);
  assert.equal(app.state.dialog, undefined);
  assert.match(app.state.toast?.text ?? "", /nothing here to rename/);
});
