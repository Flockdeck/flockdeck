// How much the views new since v1.0.7 redraw with large inputs: the Tests
// tree at its 5000-node cap, Problems at 1000 entries, coverage on a
// 20,000-line file, a debugger page of 100 variables and the merge editor
// with many conflicts. Counts are of component renders and editor work, not
// times.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { StateEffect, Text } from "@codemirror/state";
import { FileTab } from "../src/files/FileTabs.tsx";
import { setCoverage } from "../src/editor/coverage.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { TestsDock } from "../src/testing/TestsDock.tsx";
import { ResultsDock } from "../src/editor/lsp/Results.tsx";
import { LanguageStatus } from "../src/editor/lsp/LanguageStatus.tsx";
import { DebugDock } from "../src/debug/DebugDock.tsx";
import { ConflictTab } from "../src/conflict/ConflictTab.tsx";
import { Shell } from "../src/app/Shell.tsx";
import { fileKey } from "../src/files/buffers.ts";
import type { CoverSpan, LSPDiagnostic, TestNode, TestTree } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";
import { measure, measureAsync } from "./renders.ts";

async function desk(t: { after(f: () => unknown): void }, files: Record<string, string> = {}) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { host, p, app };
}

test("one test ending redraws its row of a 5000-node tree, not the tree", { timeout: 60000 }, async (t) => {
  const { app } = await desk(t);
  const nodes: TestNode[] = [{ id: 1, package: "example.com/m/a", name: "example.com/m/a", state: "running" }];
  for (let i = 2; i <= 5000; i++) nodes.push({ id: i, parent: 1, package: "example.com/m/a", test: `Test${i}`, name: `Test${i}`, state: "running" });
  const summary = { projectId: "p", run: "r1", state: "running", counts: { passed: 0, failed: 0, skipped: 0, running: 4999 }, title: "unit" };
  const tree: TestTree = { summary, folder: "", nodes };
  app.desk.tests.store.set({ summary, tree });
  const view = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => view.unmount());
  assert.equal(view.root.querySelectorAll(".tests-node").length, 5001);
  // Each read of the run is a new tree: the host's, as JSON.
  const ended = await measure("10 tests ending in a 5000-node tree", 10, (i) => {
    const next: TestTree = JSON.parse(JSON.stringify(app.desk.tests.store.get().tree));
    next.nodes[i + 1]!.state = "pass";
    next.nodes[i + 1]!.elapsed = 5;
    app.desk.tests.store.set({ tree: next, summary: { ...summary, counts: { ...summary.counts, passed: i + 1 } } });
  });
  assert.equal(ended.by.get("TestRow"), 10, "only the row of each test that ended redraws");
});

test("diagnostics for one file redraw that file of 1000 problems, not the list", { timeout: 60000 }, async (t) => {
  const files: Record<string, string> = {};
  for (let f = 0; f < 100; f++) files[`f${String(f).padStart(3, "0")}.ts`] = "x\n";
  const { host, p, app } = await desk(t, files);
  const problems = (n: number): LSPDiagnostic[] => Array.from({ length: 10 }, (_, i) => ({ range: { start: { line: i, character: 0 }, end: { line: i, character: 1 } }, severity: 1, message: `wrong ${n}.${i}` }));
  const tell = (f: number, n: number) => host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: `f${String(f).padStart(3, "0")}.ts`, diagnostics: problems(n) });
  for (let f = 0; f < 100; f++) tell(f, 0);
  app.showDock("problems");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  await settled();
  assert.equal(view.root.querySelectorAll(".lsp-row").length, 1000);
  const streamed = await measureAsync("diagnostics for 10 files, one at a time, with 1000 problems listed", async () => {
    for (let i = 0; i < 10; i++) {
      tell(i * 7, i + 1);
      await settled();
    }
  });
  assert.equal(streamed.get("FileProblems"), 10, "only the file whose problems came redraws");
  // Something else in the language store, such as a server starting, redraws none.
  const other = await measure("10 changes to the servers", 10, (i) => app.desk.lsp.store.set({ servers: { [`s${i}`]: {} as never } }));
  assert.equal(other.by.get("ProblemsView") ?? 0, 0);
});

test("another file's diagnostics draw neither the open file's editor nor the status bar, unless its count changes", { timeout: 60000 }, async (t) => {
  const { host, p, app } = await desk(t, { "a.ts": "a\n", "b.ts": "b\n" });
  const view = await mount(h(App.Provider, { value: app }, [h(FileTab, { tab: { kind: "file", path: "a.ts", checkout: "" } }), h(LanguageStatus, {})]));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const tell = (n: number) => host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: "b.ts", diagnostics: [{ range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, severity: 1, message: `wrong ${n}` }] });
  const drawn = await measureAsync("10 diagnostics for another file", async () => {
    for (let i = 0; i < 10; i++) {
      tell(i);
      await settled();
    }
  });
  assert.equal(drawn.get("FileTab") ?? 0, 0, "the open file's tab");
  assert.equal(drawn.get("CodeEditor") ?? 0, 0, "its editor");
  assert.equal(drawn.get("LanguageStatus"), 1, "the status bar, once, as the count goes from none to one error");
});

test("a burst of diagnostics for 1000 files reaches the views as one change, with each file's latest", { timeout: 60000 }, async (t) => {
  const { host, p, app } = await desk(t);
  let changes = 0;
  t.after(app.desk.lsp.store.subscribe(() => changes++));
  const tell = (f: number, message: string) => host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: `f${f}.ts`, diagnostics: [{ range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, severity: 1, message }] });
  for (let f = 0; f < 1000; f++) tell(f, "first");
  tell(0, "second");
  await until(() => Object.keys(app.desk.lsp.store.get().problems).length === 1000);
  assert.equal(changes, 1);
  assert.equal(app.desk.lsp.store.get().problems[fileKey({ projectId: p.id, checkout: "", path: "f0.ts" })]!.list[0]!.message, "second");
});

test("typing in a 20,000-line file with coverage shown keeps its marks and redraws none of them", { timeout: 60000 }, async (t) => {
  const lines = 20000;
  const { app } = await desk(t, { "big.go": Array.from({ length: lines }, (_, i) => `line ${i}`).join("\n") + "\n" });
  const states = ["covered", "missed", "partial"];
  const spans: CoverSpan[] = Array.from({ length: lines / 10 }, (_, i) => ({ from: i * 10 + 1, to: i * 10 + 10, state: states[i % 3]! }));
  app.desk.tests.store.set({ coverage: { run: "r1", checkout: "", data: { files: [{ path: "big.go", package: "m", covered: 1, total: 2, spans }] } }, coverageShown: true });
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "big.go", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".cm-cover").length > 0);
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  // Each time the marks are put again, and each mark drawn anew.
  let placed = 0;
  editor.dispatch({ effects: StateEffect.appendConfig.of(EditorView.updateListener.of((u) => (placed += u.transactions.filter((tr) => tr.effects.some((e) => e.is(setCoverage))).length))) });
  let drawn = 0;
  const seen = new window.MutationObserver((records) => {
    for (const r of records) for (const n of r.addedNodes) drawn += (n as unknown as Element).querySelectorAll?.(".cm-cover").length ?? 0;
  });
  seen.observe(view.root.querySelector(".cm-coverage") as never, { childList: true, subtree: true });
  const typing = await measure("50 keystrokes in a 20,000-line file with coverage", 50, (i) => editor.dispatch({ changes: { from: editor.state.doc.line(5).from, insert: String(i % 10) }, userEvent: "input.type" }));
  await settled();
  seen.disconnect();
  console.log(`PERF coverage while typing: placed ${placed} times, ${drawn} marks drawn, ${typing.by.get("CodeEditor") ?? 0} editor renders`);
  assert.equal(placed, 0, "typing does not put the marks again");
  assert.equal(drawn, 0, "typing on a marked line draws no mark anew");
  assert.equal(view.root.querySelector(".cm-coverage .cm-cover")?.getAttribute("title"), "Covered by the tests");
});

test("with a page of 100 variables open, opening one or the next page redraws only what changed", { timeout: 60000 }, async (t) => {
  const { host, p, app } = await desk(t, { "main.go": "line1()\nline2()\nline3()\n" });
  host.runs.set(p.id, [{ id: "r1", name: "server", command: "go run ./cmd/server" }]);
  await app.desk.runs.load(p.id);
  await app.desk.debug.setLines("main.go", [2]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  const row = (name: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".debug-var")].find((b) => b.textContent?.startsWith(`▸${name}`) || b.textContent?.startsWith(`▾${name}`) || b.textContent?.startsWith(name))!;
  await until(() => text().includes("items"));
  await settled(() => row("items").click());
  await until(() => text().includes("[99]"));

  const opening = await measureAsync("open a struct beside 100 open variables", async () => {
    await settled(() => row("opts").click());
    await until(() => text().includes("Port"));
  });
  assert.ok((opening.get("VariableNode") ?? 0) <= 3, `opening one variable redrew ${opening.get("VariableNode")} variables`);
  const paging = await measureAsync("show the next 100 of an array", async () => {
    await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.startsWith("Show 100 more"))!.click());
    await until(() => text().includes("[199]"));
  });
  assert.ok((paging.get("VariableNode") ?? 0) <= 102, `the next page redrew ${paging.get("VariableNode")} variables`);
  // A change to the debugger's store, as an evaluation starting, redraws no variable.
  const other = await measure("10 changes to the debugger's store", 10, (i) => app.desk.debug.store.set({ evaluating: { text: `x${i}`, n: i } }));
  assert.equal(other.by.get("VariableNode") ?? 0, 0);
});

test("the merge editor on a 19,400-line file of 200 conflicts: moving between blocks reads no text, and scrolling follows once", { timeout: 60000 }, async (t) => {
  const parts: string[] = [];
  for (let i = 0; i < 200; i++) parts.push(Array.from({ length: 90 }, (_, j) => `same ${i}.${j}`).join("\n"), `<<<<<<< HEAD\nmine ${i}\n=======\ntheirs ${i}\nmore ${i}\nand more ${i}\n>>>>>>> other`);
  const { host, p, app } = await desk(t, { "a.txt": parts.join("\n") + "\n", "b.txt": "other\n" });
  host.changes.set(p.id, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "a.txt" } })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".merge-pane .cm-content").length === 3);
  const [left, mid, right] = [...view.root.querySelectorAll<HTMLElement>(".merge-pane .cm-editor")].map((e) => EditorView.findFromDOM(e)!);
  await until(() => mid!.state.doc.lines > 19000);

  // The whole text of a pane, read to compare it: each costs the file's size.
  let read = 0;
  const toString = Text.prototype.toString;
  Text.prototype.toString = function (this: Text) {
    read++;
    return toString.call(this);
  };
  t.after(() => (Text.prototype.toString = toString));
  const blockLine = (i: number) => i * 97 + 92;
  const moving = await measure("caret to 20 blocks in turn", 20, (i) => mid!.dispatch({ selection: { anchor: mid!.state.doc.line(blockLine(i + 1)).from } }));
  console.log(`PERF moving between blocks: ${read} texts read`);
  assert.equal(read, 0, "moving between blocks reads no pane's text");
  assert.ok(view.root.querySelector(".merge-block.is-current"), "the current block is marked");
  assert.equal(moving.by.get("MergeEditor"), 20);

  // Scrolling: the panes put in step cause scroll events of their own, maybe
  // a frame later, which are not followed back.
  const heights = { calls: 0 };
  const at = EditorView.prototype.lineBlockAtHeight;
  EditorView.prototype.lineBlockAtHeight = function (this: EditorView, h: number) {
    heights.calls++;
    return at.call(this, h);
  };
  t.after(() => (EditorView.prototype.lineBlockAtHeight = at));
  // The browser keeps less than was put near a short pane's end: theirs stops at 30,000.
  let kept = 0;
  Object.defineProperty(right!.scrollDOM, "scrollTop", { configurable: true, get: () => kept, set: (v: number) => (kept = Math.min(v, 30000)) });
  const scrolling = await measureAsync("20 scrolls of the result, each echoed by the other panes a frame later", async () => {
    for (let i = 1; i <= 20; i++) {
      const before = [left!, right!].map((v) => v.scrollDOM.scrollTop);
      mid!.scrollDOM.scrollTop = i * 2000;
      mid!.scrollDOM.dispatchEvent(new window.Event("scroll") as unknown as Event);
      await new Promise((r) => window.requestAnimationFrame(r));
      // A pane the browser moved says so; one it did not, as theirs held at its end, does not.
      for (const [n, v] of [left!, right!].entries()) if (v.scrollDOM.scrollTop !== before[n]) v.scrollDOM.dispatchEvent(new window.Event("scroll") as unknown as Event);
      assert.equal(mid!.scrollDOM.scrollTop, i * 2000, "an echo moved the pane scrolled");
    }
  });
  console.log(`PERF scrolling: ${heights.calls} top lines found`);
  assert.equal(heights.calls, 20, "each scroll is followed once, its echoes not at all");
  assert.equal([...scrolling.values()].reduce((a, b) => a + b, 0), 0, "scrolling draws no component");

  // An edit to another file draws nothing of the merge.
  await app.buffers.open({ projectId: p.id, checkout: "", path: "b.txt" });
  const key = fileKey({ projectId: p.id, checkout: "", path: "b.txt" });
  await until(() => app.buffers.get(key)?.status === "ready");
  const other = await measure("10 edits to another file", 10, (i) => app.buffers.edit(key, `other ${i}\n`));
  assert.equal(other.by.get("ConflictTab") ?? 0, 0);
});

test("a session's state changing redraws its own row of 40, and not the stripe, the toolbar, the changes, the team or review", { timeout: 60000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const list = Array.from({ length: 40 }, (_, i) => host.addSession(p.id, `s${i}`, { state: "idle" }));
  // The first git reads answer late, as on a loaded machine: what they draw
  // is drawn before the counting starts.
  for (const m of ["vcs.status", "vcs.repos"]) host.took.set(m, 300);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.showTool("sessions", false);
  await until(() => view.root.querySelectorAll(".session-row").length === 40 && app.state.status !== undefined && app.state.repos !== undefined);
  await settled();
  const flip = async (n: number) => {
    for (let i = 0; i < n; i++) {
      host.setSession(list[i]!.id, { state: i % 2 ? "idle" : "working" });
      await settled();
    }
    await new Promise((r) => setTimeout(r, 100));
    await settled();
  };
  const sessions = await measureAsync("10 session events with Sessions open", () => flip(10));
  // Before, each event drew all 40 rows, the 13 stripe buttons and the toolbar.
  assert.equal(sessions.get("SessionRow"), 10, "one row an event");
  for (const name of ["Stripe", "Toolbar", "NoSessions"]) assert.ok(!sessions.has(name), `${name} drawn ${sessions.get(name)} times`);
  app.showTool("changes", false);
  await until(() => !!view.root.querySelector(".changes-list"));
  const changes = await measureAsync("10 session events with Changes open", () => flip(10));
  // Drawn only for the git status the events read again, which is read once a burst.
  assert.ok((changes.get("ChangesTool") ?? 0) <= 2, `the changes drawn ${changes.get("ChangesTool")} times`);
  // Neither the team, which none of these sessions is in, nor review's cards.
  for (const tool of ["team", "review"] as const) {
    app.showTool(tool, false);
    await new Promise((r) => setTimeout(r, 300));
    await settled();
    const drawn = await measureAsync(`10 session events with ${tool} open`, () => flip(10));
    for (const name of ["TeamTool", "MergeCard", "Checks"]) assert.ok(!drawn.has(name), `${name} drawn ${drawn.get(name)} times`);
  }
});
