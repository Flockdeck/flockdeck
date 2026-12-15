// The Structure tool window: a file's symbols as a tree that follows the caret.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { LSPDocumentSymbol } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { StructureTool } from "../src/structure/Structure.tsx";
import { caretRow, filterRows, holderText, maxHolderText, symbolsAt, treeRows } from "../src/structure/model.ts";
import { button, mount, settled, until } from "./dom.ts";

const span = (line: number, from: number, toLine: number, to: number) => ({ start: { line, character: from }, end: { line: toLine, character: to } });
const sym = (name: string, kind: string, range: ReturnType<typeof span>, selection: ReturnType<typeof span>, children?: LSPDocumentSymbol[]): LSPDocumentSymbol => ({
  name,
  kind,
  range,
  selection,
  ...(children ? { children } : {}),
});

// type Server struct { Start(); Stop() }, then func main().
const tree = [
  sym("Server", "struct", span(0, 0, 3, 1), span(0, 5, 0, 11), [
    sym("Start", "method", span(1, 2, 1, 20), span(1, 2, 1, 7)),
    sym("Stop", "method", span(2, 2, 2, 20), span(2, 2, 2, 6)),
  ]),
  sym("main", "function", span(5, 0, 7, 1), span(5, 5, 5, 9)),
];

test("the symbols at a place are those that hold it, outermost first", () => {
  assert.deepEqual(symbolsAt(tree, { line: 2, character: 4 }), ["0", "0/1"]);
  assert.deepEqual(symbolsAt(tree, { line: 0, character: 0 }), ["0"]);
  assert.deepEqual(symbolsAt(tree, { line: 4, character: 0 }), []);
});

test("a collapsed symbol hides its children, and the caret's row is then the symbol that holds it", () => {
  assert.deepEqual(treeRows(tree, new Set()).map((r) => `${r.depth}${r.symbol.name}`), ["0Server", "1Start", "1Stop", "0main"]);
  const rows = treeRows(tree, new Set(["0"]));
  assert.deepEqual(rows.map((r) => r.symbol.name), ["Server", "main"]);
  assert.equal(caretRow(rows, ["0", "0/1"]), "0");
  assert.equal(caretRow(treeRows(tree, new Set()), ["0", "0/1"]), "0/1");
});

test("a filter lists the matching symbols flat, with what holds each", () => {
  const rows = filterRows(tree, " ST");
  assert.deepEqual(rows.map((r) => [r.symbol.name, r.depth, r.holders.join(".")]), [["Start", 0, "Server"], ["Stop", 0, "Server"]]);
});

async function setup(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.go": "type Server struct\n  Start\n  Stop\n}\n\nfunc main() {\n}\n" });
  host.symbols.set("a.go", tree);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.openFile("a.go");
  app.store.set({ cursor: { line: 3, col: 5 } });
  const view = await mount(h(App.Provider, { value: app }, h(StructureTool, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll<HTMLButtonElement>(".tree-row")];
  const names = () => rows().map((r) => r.querySelector(".tree-name")!.textContent);
  await until(() => rows().length > 0);
  return { app, view, rows, names };
}

const press = (el: HTMLElement, key: string) => settled(() => el.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })));

test("the structure marks the caret's symbol, follows the caret, and a pick goes to the symbol", { timeout: 20000 }, async (t) => {
  const { app, rows, names } = await setup(t);
  const current = () => rows().find((r) => r.getAttribute("aria-selected") === "true")?.querySelector(".tree-name")?.textContent;
  assert.deepEqual(names(), ["Server", "Start", "Stop", "main"]);
  assert.equal(current(), "Stop");
  await settled(() => app.store.set({ cursor: { line: 7, col: 1 } }));
  assert.equal(current(), "main");
  await settled(() => rows()[1]!.click());
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.go", checkout: "", line: 2, col: 3 });
});

test("the structure works from the keyboard: arrows fold and move, the filter narrows and Enter goes", { timeout: 20000 }, async (t) => {
  const { app, view, rows, names } = await setup(t);
  const server = rows()[0]!;
  assert.equal(server.getAttribute("aria-expanded"), "true");
  await press(server, "ArrowLeft");
  assert.deepEqual(names(), ["Server", "main"]);
  assert.equal(rows()[0]!.getAttribute("aria-expanded"), "false");
  // The caret is in Stop, now hidden: the symbol that holds it is marked.
  assert.equal(rows()[0]!.getAttribute("aria-selected"), "true");
  await press(rows()[0]!, "ArrowRight");
  assert.deepEqual(names(), ["Server", "Start", "Stop", "main"]);
  rows()[0]!.focus();
  await press(rows()[0]!, "ArrowDown");
  assert.ok(document.activeElement === rows()[1]);
  await press(rows()[1]!, "ArrowLeft");
  assert.ok(document.activeElement === rows()[0], "Left on a child goes to its parent");

  const filter = view.root.querySelector<HTMLInputElement>("input[aria-label='Filter symbols']")!;
  filter.value = "st";
  await settled(() => filter.dispatchEvent(new Event("input", { bubbles: true })));
  assert.deepEqual(names(), ["Start", "Stop"]);
  assert.equal(view.root.querySelector("[role=status]")?.textContent, "2 symbols match.", "a screen reader hears what the filter left");
  assert.match(rows()[0]!.textContent ?? "", /Server · method/);
  // A filter that leaves nothing offers to clear it.
  filter.value = "zzz";
  await settled(() => filter.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(view.root, "Clear filter").click());
  assert.deepEqual(names(), ["Server", "Start", "Stop", "main"]);
  filter.value = "st";
  await settled(() => filter.dispatchEvent(new Event("input", { bubbles: true })));
  filter.focus();
  await press(filter, "ArrowDown");
  assert.ok(document.activeElement === rows()[1], "Down from the filter goes to the caret's symbol");
  await press(rows()[0]!, "ArrowUp");
  await press(filter, "Enter");
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.go", checkout: "", line: 2, col: 3 });
});

test("the structure says why it has nothing to show", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "notes.txt": "hi\n", "b.go": "package b\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(StructureTool, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  assert.match(text(), /Open a file to see its structure/);
  await settled(() => app.openFile("notes.txt"));
  assert.match(text(), /No language server reads this file/);
  await settled(() => app.openFile("b.go"));
  await until(() => text().includes("reports no symbols"));
});

test("a filtered row names what holds it in a bounded line, innermost kept", () => {
  // A server may nest symbols thousands deep: naming every holder on every
  // row would be hundreds of megabytes of text.
  const name = (i: number) => `n${i}`.padEnd(150, "a");
  let deep: LSPDocumentSymbol = { name: name(1999), kind: "field", range: span(0, 0, 0, 1), selection: span(0, 0, 0, 1) };
  for (let i = 1998; i >= 0; i--) deep = { name: name(i), kind: "struct", range: span(0, 0, 0, 1), selection: span(0, 0, 0, 1), children: [deep] };
  const rows = filterRows([deep], "a");
  assert.equal(rows.length, 2000);
  for (const r of rows) assert.ok(holderText(r.holders).length <= maxHolderText, `${holderText(r.holders).length} characters`);
  assert.ok(holderText(rows.at(-1)!.holders).endsWith(name(1998)));
  assert.equal(holderText(["Server", "Start"]), "Server.Start");
  assert.equal(holderText([]), "");
});

test("the structure is a tree with one Tab stop, which stays on the row last used, and typing goes to a name", { timeout: 20000 }, async (t) => {
  const { app, view, rows, names } = await setup(t);
  assert.equal(view.root.querySelector(".tool-body")?.getAttribute("role"), "tree");
  assert.deepEqual(rows().map((r) => [r.getAttribute("role"), r.getAttribute("aria-level")]), [["treeitem", "1"], ["treeitem", "2"], ["treeitem", "2"], ["treeitem", "1"]]);
  const stops = () => rows().filter((r) => r.tabIndex === 0).map((r) => r.querySelector(".tree-name")!.textContent);
  assert.deepEqual(stops(), ["Stop"], "the caret's symbol is the way in");

  rows()[3]!.focus();
  await settled();
  assert.deepEqual(stops(), ["main"]);
  // A redraw keeps the stop where it was used last, as when the tree is entered again.
  await press(rows()[0]!, "ArrowLeft");
  await press(rows()[0]!, "ArrowRight");
  assert.deepEqual(names(), ["Server", "Start", "Stop", "main"]);
  assert.deepEqual(stops(), ["main"]);

  // Type-ahead: a letter goes to the next name that starts with it, more letters narrow it.
  await press(rows()[3]!, "s");
  assert.ok(document.activeElement === rows()[0], "s from main goes round to Server");
  await press(rows()[0]!, "t");
  assert.ok(document.activeElement === rows()[1], "st is Start");
  // Enter chooses the row, as a click does.
  await press(rows()[1]!, "Enter");
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.go", checkout: "", line: 2, col: 3 });
});
