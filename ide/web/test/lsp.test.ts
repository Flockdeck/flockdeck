// The language servers: files reaching their server, problems, and going from
// code to code with implementations, hierarchies and documentation.
import { mount, settled, until } from "./dom.ts";
import { parsed } from "./parsed.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { javascript } from "@codemirror/lang-javascript";
import { go } from "@codemirror/lang-go";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Buffers, fileKey } from "../src/files/buffers.ts";
import { applyEdits, editMatches, errorCounts, languageName, Lsp } from "../src/editor/lsp/model.ts";
import { plain, symbolsAt } from "../src/editor/lsp/extension.ts";
import { keepLineCounts, offsetIn, posAt } from "../src/editor/lsp/places.ts";
import type { Transport } from "../src/net/transport.ts";
import { MaxLSPText } from "../../proto/ts/proto.ts";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { ResultsDock } from "../src/editor/lsp/Results.tsx";

const at = (line: number, character: number) => ({ line, character });
const edit = (a: number, b: number, c: number, d: number, newText: string) => ({ range: { start: at(a, b), end: at(c, d) }, newText });

test("edits are applied against the text as it was, keeping its line ends", () => {
  assert.equal(applyEdits("one\ntwo\nthree", [edit(0, 0, 0, 3, "1"), edit(2, 0, 2, 5, "3")]), "1\ntwo\n3");
  assert.equal(applyEdits("a\r\nb\r\n", [edit(1, 0, 1, 0, "x\n")]), "a\r\nx\r\nb\r\n");
  assert.equal(applyEdits("ab", [edit(0, 1, 0, 1, "1"), edit(0, 1, 0, 1, "2")]), "a12b");
  // Past the end of a line stops at the line end.
  assert.equal(applyEdits("ab\ncd", [edit(0, 9, 0, 9, "!"), edit(9, 0, 9, 0, "?")]), "ab!\ncd?");
});

test("the breadcrumb names the functions the cursor is in, and where each name is", () => {
  const ts = parsed(EditorState.create({ doc: "class A { run() { return 1; } }\nexport function submit() { x }", extensions: javascript({ typescript: true }) }));
  assert.deepEqual(symbolsAt(ts, 20), [{ name: "A", line: 1, col: 7 }, { name: "run", line: 1, col: 11 }]);
  assert.deepEqual(symbolsAt(ts, ts.doc.length - 2), [{ name: "submit", line: 2, col: 17 }]);
  const g = parsed(EditorState.create({ doc: "package p\n\nfunc (s *S) Run() {\n\tx()\n}\n", extensions: go() }));
  assert.deepEqual(symbolsAt(g, g.doc.toString().indexOf("x()")).map((c) => c.name), ["Run"]);
});

test("a parsed state's tree reaches the end of a document past what a new state parses", () => {
  // A new state parses its first 3000 characters at most, as one under load stops early.
  const doc = `${"// filler\n".repeat(400)}export function last() { x }`;
  const state = parsed(EditorState.create({ doc, extensions: javascript({ typescript: true }) }));
  assert.deepEqual(symbolsAt(state, doc.length - 2).map((c) => c.name), ["last"]);
});

const waitFor = async (what: () => boolean) => {
  for (let i = 0; i < 500 && !what(); i++) await new Promise((r) => setTimeout(r, 5));
  assert.ok(what(), "timed out");
};

test("a Python file reaches its server, and its errors are counted under Python", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "app.py": "x = oops\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "app.py" };
  await buffers.open(ref);
  await waitFor(() => lsp.store.get().problems[fileKey(ref)] !== undefined);
  const counts = errorCounts(lsp.store.get().problems, p.id, "");
  assert.deepEqual(counts.map((c) => `${languageName(c.language)}: ${c.errors}`), ["Python: 1"]);
  lsp.dispose();
});

test("a file too large for its server is measured once, not again as other files are typed in", async () => {
  const host = new FakeHost();
  const big = "x".repeat(MaxLSPText + 1);
  const p = host.addProject("orchard", "/o", { "big.ts": big, "a.ts": "let a = 1;\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  await buffers.open({ projectId: p.id, checkout: "", path: "big.ts" });
  const small = { projectId: p.id, checkout: "", path: "a.ts" };
  await buffers.open(small);
  const encode = TextEncoder.prototype.encode;
  let measured = 0;
  TextEncoder.prototype.encode = function (this: TextEncoder, s?: string) {
    if (s === big) measured++;
    return encode.call(this, s);
  };
  try {
    for (let i = 0; i < 5; i++) buffers.edit(fileKey(small), `let a = ${i};\n`);
  } finally {
    TextEncoder.prototype.encode = encode;
  }
  assert.equal(measured, 0);
  lsp.dispose();
});

test("a file longer than its server's limit in characters is not encoded to be measured, as each pause in typing it would", async () => {
  const host = new FakeHost();
  const big = "x".repeat(MaxLSPText + 1);
  const p = host.addProject("orchard", "/o", { "big.ts": big });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "big.ts" };
  await buffers.open(ref);
  const encode = TextEncoder.prototype.encode;
  let measured = 0;
  TextEncoder.prototype.encode = function (this: TextEncoder, s?: string) {
    if ((s?.length ?? 0) > MaxLSPText) measured++;
    return encode.call(this, s);
  };
  measured = 0;
  try {
    // Typed in: a new text, which a pause sends.
    buffers.edit(fileKey(ref), big + "y");
    assert.equal(await lsp.flush(fileKey(ref)), false, "too large to send");
  } finally {
    TextEncoder.prototype.encode = encode;
  }
  assert.equal(measured, 0);
  lsp.dispose();
});

test("buffers reach the server, errors come back, and a quick fix is left unsaved", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let x = oops;\n", "notes.txt": "oops" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  let mayAsk = true;
  const lsp = new Lsp(t, buffers, () => mayAsk, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  const key = fileKey(ref);
  await buffers.open(ref);
  await buffers.open({ ...ref, path: "notes.txt" });
  await waitFor(() => lsp.store.get().problems[key] !== undefined);
  assert.deepEqual([...host.synced.keys()], ["a.ts"]);
  assert.deepEqual(errorCounts(lsp.store.get().problems, p.id, ""), [{ language: "typescript", errors: 1 }]);

  buffers.edit(key, "let y = oops;\n");
  await waitFor(() => host.synced.get("a.ts") === "let y = oops;\n");

  const [fix] = await lsp.actions(ref, at(0, 8), at(0, 12));
  assert.deepEqual(await lsp.apply(ref, fix!), ["a.ts"]);
  assert.equal(buffers.get(key)!.text, "let y = ok;\n");
  assert.notEqual(buffers.get(key)!.text, buffers.get(key)!.saved);
  await waitFor(() => lsp.store.get().problems[key] === undefined);

  const used = await lsp.usages(ref, at(0, 4), "y");
  assert.equal(used.locations[0]!.preview, "the line");

  buffers.forget(key);
  await waitFor(() => !host.synced.has("a.ts"));

  mayAsk = false; // a device that can only watch sends nothing
  await buffers.open(ref);
  await new Promise((r) => setTimeout(r, 30));
  assert.equal(host.synced.size, 0);
  lsp.dispose();
  t.close();
});

test("Optimize imports is the server's tidying of the whole file, and there is none for a file already tidy", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "import b\nimport a\nlet x = 1;\n", "b.ts": "import a\nimport b\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = (path: string) => ({ projectId: p.id, checkout: "", path });
  await buffers.open(ref("a.ts"));
  await buffers.open(ref("b.ts"));
  const action = await lsp.organizeImports(ref("a.ts"), at(3, 0));
  assert.equal(action?.title, "Organize imports");
  await lsp.apply(ref("a.ts"), action!);
  assert.equal(buffers.store.get().all[fileKey(ref("a.ts"))]?.text, "import a\nimport b\nlet x = 1;\n");
  assert.equal(await lsp.organizeImports(ref("b.ts"), at(2, 0)), undefined, "a quick fix is not taken for it");

  // Typed in after it was offered: its edits would land in the wrong place.
  const fix = (await lsp.actions(ref("b.ts"), at(0, 0), at(0, 1)))[0]!;
  buffers.edit(fileKey(ref("b.ts")), "// new\nimport a\nimport b\n");
  await assert.rejects(lsp.apply(ref("b.ts"), fix), /b.ts changed since this was offered/);
  assert.equal(buffers.store.get().all[fileKey(ref("b.ts"))]?.text, "// new\nimport a\nimport b\n");
  lsp.dispose();
});

test("a hover is shown without its markdown", () => {
  const fence = "`".repeat(3);
  const got = plain([fence + "go", "func F()", fence, "", "---", "", "See [`p.F` on pkg](https://x)"].join("\n"));
  assert.equal(got, "func F()\n\nSee p.F on pkg");
});

// The editor splits a CRLF file only at CRLF, so a stray LF stayed inside its
// line and every place after it was a line off from what the server said.
test("places count every line ending, as servers do, also in a file that mixes them", () => {
  for (const sep of ["\r\n", "\n"]) {
    const text = sep === "\r\n" ? "a\r\nb\nc\r\nd" : "a\nb\rc\nd";
    const doc = EditorState.create({ doc: text, extensions: EditorState.lineSeparator.of(sep) }).doc;
    assert.equal(doc.lines, 3, sep);
    const d = doc.toString().indexOf("d");
    assert.deepEqual(posAt(doc, d), at(3, 0), sep);
    assert.equal(offsetIn(doc, at(3, 0)), d, sep);
    assert.equal(offsetIn(doc, at(2, 0)), doc.toString().indexOf("c"), sep);
    assert.deepEqual(posAt(doc, doc.toString().indexOf("c")), at(2, 0), sep);
    assert.equal(offsetIn(doc, at(1, 9)), doc.toString().indexOf("b") + 1, "kept within its line");
    assert.equal(offsetIn(doc, at(9, 0)), doc.length);
  }
  const plainDoc = EditorState.create({ doc: "x\nyé\nz" }).doc;
  assert.deepEqual(posAt(plainDoc, 4), at(1, 2));
  assert.equal(offsetIn(plainDoc, at(2, 0)), 5);
});

// A question asked while the text was on its way went ahead of it, and was
// answered about the text before.
test("a question waits for the text that is on its way", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let x = 1;\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const order: string[] = [];
  let release = () => {};
  const held = new Promise<void>((r) => (release = r));
  const slow = {
    ...t,
    on: t.on.bind(t),
    stream: t.stream.bind(t),
    call: (async (method: string, params: unknown) => {
      if (method === "lsp.sync") await held;
      order.push(method);
      return (t.call as (m: string, q: unknown) => Promise<unknown>)(method, params);
    }) as Transport["call"],
  } as Transport;
  const buffers = new Buffers(t);
  const lsp = new Lsp(slow, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  await buffers.open(ref);
  const asked = lsp.places("definitions", ref, at(0, 4), "");
  await new Promise((r) => setTimeout(r, 20));
  release();
  await asked;
  assert.deepEqual(order.filter((m) => m !== "lsp.status"), ["lsp.sync", "lsp.definition"]);
  lsp.dispose();
  t.close();
});

test("a preview lists each place an edit changes, on its first line", () => {
  assert.deepEqual(editMatches("let a = a;\nb\n", [edit(0, 8, 0, 9, "x"), edit(0, 4, 0, 5, "x")]), [
    { line: 1, before: "let ", text: "a", with: "x", after: " = a;" },
    { line: 1, before: "let a = ", text: "a", with: "x", after: ";" },
  ]);
  assert.deepEqual(editMatches("ab\r\ncd\r\n", [edit(0, 1, 1, 1, "-")]), [{ line: 1, before: "a", text: "b\nc", with: "-", after: "d" }]);
});

test("a rename is previewed file by file, then saved where nothing else was unsaved, so local history keeps the version before", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let oops = 1;\n", "b.ts": "oops();\noops;\n", "c.ts": "nothing\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  await buffers.open(ref);
  assert.deepEqual((await lsp.prepareRename(ref, at(0, 5))).range, { start: at(0, 4), end: at(0, 8) });
  await assert.rejects(lsp.prepareRename(ref, at(0, 13)), /nothing here to rename/);
  // a.ts has an edit of its own, which the rename is left among.
  buffers.edit(fileKey(ref), "let oops = 2;\n");
  const action = await lsp.rename(ref, at(0, 4), "fine");
  const preview = await lsp.preview(ref, action);
  assert.deepEqual(
    preview.map((f) => [f.path, f.unsaved, f.matches.map((m) => m.line)]),
    [["a.ts", true, [1]], ["b.ts", false, [1, 2]]],
  );
  assert.deepEqual(await lsp.applyAndSave(ref, action), ["a.ts"]);
  assert.equal(buffers.get(fileKey(ref))!.text, "let fine = 2;\n");
  assert.equal(host.files.get(p.id)!.get("a.ts")!.text, "let oops = 1;\n", "a.ts is left unsaved");
  assert.equal(host.files.get(p.id)!.get("b.ts")!.text, "fine();\nfine;\n");
  const kept = host.history.get(p.id)!.filter((v) => v.entry.path === "b.ts").map((v) => v.text);
  assert.deepEqual(kept, ["oops();\noops;\n", "fine();\nfine;\n"]);
  lsp.dispose();
  t.close();
});

test("another open file's typing not yet sent reaches the server before a rename is asked, so its edits land in the right place", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let oops = 1;\n", "b.ts": "oops();\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  // Typing waits a minute before it is sent on its own.
  const lsp = new Lsp(t, buffers, () => true, 60_000);
  await lsp.load(p.id, "");
  const ref = (path: string) => ({ projectId: p.id, checkout: "", path });
  await buffers.open(ref("a.ts"));
  await buffers.open(ref("b.ts"));
  await lsp.flush(fileKey(ref("b.ts")));
  buffers.edit(fileKey(ref("b.ts")), "// first\noops();\n");
  const action = await lsp.rename(ref("a.ts"), at(0, 4), "fine");
  await lsp.apply(ref("a.ts"), action);
  assert.equal(buffers.get(fileKey(ref("b.ts")))!.text, "// first\nfine();\n");
  lsp.dispose();
  t.close();
});

test("signatures and inlay hints come from the server", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let n = add(1, \n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  await buffers.open(ref);
  const help = await lsp.signatureHelp(ref, at(0, 15));
  assert.equal(help.signatures[0]!.label, "add(a: number, b: number): number");
  assert.equal(help.parameter, 1);
  assert.deepEqual(await lsp.inlayHints(ref, { start: at(0, 0), end: at(1, 0) }), [{ position: at(0, 5), label: ": number", kind: "type", padLeft: false }]);
  lsp.dispose();
  t.close();
});

test("several definitions are listed with the usages, and one is gone to", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "let oops = 1;\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const lsp = new Lsp(t, buffers, () => true, 5);
  await lsp.load(p.id, "");
  const ref = { projectId: p.id, checkout: "", path: "a.ts" };
  await buffers.open(ref);
  const one = await lsp.places("definitions", ref, at(0, 4), "oops");
  assert.equal(one.listed, false);
  assert.equal(one.to?.range.start.line, 1);
  assert.equal(lsp.store.get().usages, undefined);
  const many = await lsp.places("definitions", ref, at(0, 9), "run");
  assert.deepEqual(many, { listed: true });
  const listed = lsp.store.get().usages!;
  assert.equal(listed.kind, "definitions");
  assert.equal(listed.query, "run");
  assert.deepEqual(listed.locations.map((l) => l.preview), ["definition 1", "definition 3"]);
  // Find usages afterwards lists usages again.
  assert.equal((await lsp.usages(ref, at(0, 4), "oops")).kind, undefined);
  assert.equal(lsp.store.get().usages!.kind, undefined);
  lsp.dispose();
  t.close();
});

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

test("typing in a long plain file places the caret without reading every line again, and a stray line ending typed is still counted", () => {
  let state = EditorState.create({ doc: Array.from({ length: 50000 }, (_, i) => `line ${i}`).join("\n"), extensions: [keepLineCounts, EditorState.lineSeparator.of("\n")] });
  assert.deepEqual(posAt(state.doc, state.doc.line(3).from + 2), { line: 2, character: 2 });
  const proto = Object.getPrototypeOf(state.doc) as { iterLines: (...a: unknown[]) => unknown };
  const real = proto.iterLines;
  let reads = 0;
  proto.iterLines = function (this: unknown, ...a: unknown[]) {
    reads++;
    return real.apply(this, a);
  };
  try {
    for (let i = 0; i < 20; i++) {
      state = state.update({ changes: { from: 0, insert: "x" } }).state;
      assert.deepEqual(posAt(state.doc, state.doc.line(3).from), { line: 2, character: 0 });
    }
    assert.equal(reads, 0, "a keystroke read every line");
    // A lone \r typed into a line splits it for a language server.
    state = state.update({ changes: { from: 1, insert: "\r" } }).state;
    assert.deepEqual(posAt(state.doc, state.doc.line(3).from), { line: 3, character: 0 });
  } finally {
    proto.iterLines = real;
  }
});
