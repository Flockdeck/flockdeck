// How much the window redraws with large inputs: a 50k-file checkout, a
// 20k-line file with its structure open, 100k commits, 500 TODO items and
// 200 bookmarks. Counts are of component renders, which do not depend on the
// machine; the times printed are for reading, not asserted.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Shell } from "../src/app/Shell.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fileKey } from "../src/files/buffers.ts";
import { mount, settled, until, window } from "./dom.ts";
import { measure, measureAsync } from "./renders.ts";

after(() => window.happyDOM.close());

const bigLines = 20000;
const symbolCount = 2000;

async function desk() {
  const host = new FakeHost();
  const files: Record<string, string> = {};
  for (let d = 0; d < 50; d++) for (let f = 0; f < 1000; f++) files[`d${d}/f${f}.ts`] = d === 0 && f < 500 ? `// TODO item ${f}\n` : "x\n";
  files["big.go"] = Array.from({ length: bigLines }, (_, i) => `line ${i}`).join("\n") + "\n";
  const p = host.addProject("orchard", "/o", files);
  const at = (line: number) => ({ start: { line, character: 0 }, end: { line, character: 4 } });
  host.symbols.set("big.go", Array.from({ length: symbolCount }, (_, i) => ({ name: `fn${i}`, kind: "function", range: at(i * 10), selection: at(i * 10) })));
  host.commits = Array.from({ length: 100000 }, (_, i) => ({ id: i.toString(16).padStart(40, "0"), parents: [], author: "Ada", email: "a@x", date: "2026-03-01T10:00:00Z", subject: `Change ${i}` }));
  const storage = memoryStorage();
  storage.setItem(`flockdeck.bookmarks.${p.id}`, JSON.stringify(Array.from({ length: 200 }, (_, i) => ({ checkout: "", path: "big.go", line: i * 50 + 1, col: 1 }))));
  const app = new Controller(createClient(host.connect), storage);
  await settled();
  return { host, p, app };
}

test("typing in a large file with Structure and TODO open redraws only what changed", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.openFile("big.go");
  app.showTool("structure", false);
  app.showDock("todo");
  await until(() => view.root.querySelectorAll(".tree-row").length === symbolCount, 60000);
  await until(() => /500 items/.test(view.root.textContent ?? ""), 60000);
  const ref = app.fileRef({ path: "big.go", checkout: "" });
  await until(() => !!app.buffers.get(fileKey(ref)));

  const caret = await measure("50 caret moves", 50, (i) => app.store.set({ cursor: { line: (i + 1) * 10 + 1, col: 2 } }));
  // Typed into the editor, as a keystroke is: text set on the buffer from
  // elsewhere is another view's edit, which the editor takes in and which
  // moves its caret. The caret goes first to a line no symbol covers, as the
  // symbols here cover only their first four characters.
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  const type = () => {
    const head = editor.state.selection.main.head;
    editor.dispatch({ changes: { from: head, insert: "x" }, selection: { anchor: head + 1 }, userEvent: "input.type" });
  };
  await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.line(2).from } }));
  // One key first, so the caret's mark has moved before the count starts.
  await settled(type);
  await until(() => app.buffers.get(fileKey(ref))!.text.includes("\nxline 1\n"));
  await settled();
  const typing = await measure("50 keystrokes", 50, type);
  // A caret move redraws the two rows whose mark moves, not the whole structure; a keystroke none.
  // Each move lands on another symbol, so its mark moves: two rows, the one
  // left and the one reached; the first move leaves none.
  const marked = caret.by.get("SymbolLine") ?? 0;
  assert.ok(marked >= 50 && marked <= 2 * 50, `caret: ${marked} symbol rows drawn`);
  assert.ok((typing.by.get("SymbolLine") ?? 0) === 0, `typing: ${typing.by.get("SymbolLine")} symbol rows drawn`);
  assert.ok(!caret.by.has("TodoView"), "a caret move does not redraw the TODO view");
  assert.ok(!caret.by.has("StatusBar"), "a caret move redraws the caret's place, not the status bar");
  // The tab strip follows which files are unsaved, not their text.
  for (const name of ["GroupTab", "EditorArea", "Disconnected", "StructureTool", "FileStructure"]) assert.ok(!typing.by.has(name), `typing drew ${name} ${typing.by.get(name)} times`);
});

test("the git log pages through 100k commits", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.open({ kind: "gitLog", checkout: "" });
  await until(() => !!view.root.querySelector(".diff-rows .change-path"), 60000);
  const more = () => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Load more") as HTMLButtonElement | undefined;
  const paging = await measureAsync("20 pages of the git log", async () => {
    for (let i = 0; i < 20; i++) {
      const n = view.root.querySelectorAll(".change-path").length;
      await settled(() => more()!.click());
      await until(() => view.root.querySelectorAll(".change-path").length > n, 60000);
    }
  });
  // A page is drawn once, with its button's wait, not again for each row.
  assert.ok((paging.get("GitLogTab") ?? 0) <= 2 * 20, `${paging.get("GitLogTab")} git log draws for 20 pages`);
  const caret = await measure("50 caret moves with 2100 commits listed", 50, (i) => app.store.set({ cursor: { line: i + 1, col: 1 } }));
  assert.ok(!caret.by.has("GitLogTab"), "a caret move does not redraw the git log");
});

test("the file tree draws only the rows a folder adds, and none on a caret move", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.showTool("files", false);
  await until(() => !!view.root.querySelector('[data-path="d0"]'), 60000);
  const opening = await measureAsync("open five folders of 1000 files", async () => {
    for (let d = 0; d < 5; d++) {
      await settled(() => view.root.querySelector<HTMLElement>(`[data-path="d${d}"]`)!.click());
      await until(() => !!view.root.querySelector(`[data-path="d${d}/f999.ts"]`), 60000);
    }
  });
  // Each new row once, and each opened folder's row again for its marker: the rows above are not drawn again.
  assert.ok((opening.get("FileLine") ?? 0) <= 5 * 1000 + 5 * 2, `${opening.get("FileLine")} rows drawn for 5000 new ones`);
  const caret = await measure("50 caret moves with 5000 tree rows", 50, (i) => app.store.set({ cursor: { line: i + 1, col: 1 } }));
  assert.ok(!caret.by.has("FileLine") && !caret.by.has("FileTree"), "a caret move does not redraw the file tree");
});
