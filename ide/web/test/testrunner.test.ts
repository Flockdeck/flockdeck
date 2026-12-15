// The test runner in the window: a go test run configuration run into a tree
// of packages, tests and subtests, the output of the one chosen with its
// files linked, reruns, and the run mark beside a test function.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Compartment, EditorState } from "@codemirror/state";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { TestsDock } from "../src/testing/TestsDock.tsx";
import { byPackage, countsText, elapsedText, failedPicks, historyDiff, listed, places, testFuncOf, whyNoCoverage, whyNoTests } from "../src/testing/tests.ts";
import { findAgainMs, findAtOnceLines, testAtCaret, testMarks } from "../src/editor/testmarks.ts";
import { finderOf, goMain, goTests, isJsTest, isPyTest, jsTests, mainConfig, newMainConfig, pyTests, runActions, testConfig, type RunWindow } from "../src/testing/marks.ts";
import type { RunConfig, TestTree } from "../../proto/ts/proto.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { clipboard, isOff, mount, settled, until, window } from "./dom.ts";
import { fileKey } from "../src/files/buffers.ts";

const testFile = ["package a", "", 'import "testing"', "", "func TestOK(t *testing.T) {}", "", "func helper() {}", "", "func TestTable(t *testing.T) {", "\tt.Run(\"empty\", nil)", "}", "", "func TestMain(m *testing.M) {}"].join("\n");

const jsFile = [
  'import { describe, it } from "vitest";',
  'describe("math", () => {',
  '  it("adds (a + b)", () => {});',
  "  describe(`with ${kind}`, () => {",
  '    it("is not named", () => {});',
  "  });",
  '  it.only("subtracts", () => {});',
  "});",
  "test('alone', () => {});",
].join("\n");

async function setUp(t: { after(f: () => unknown): void }, role: "owner" | "watch" = "owner") {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/work/orchard", {
    "a/a_test.go": testFile,
    "main.go": "package main",
    "cmd/tool/main.go": "package main\n\nfunc main() {}\n",
    "test/math.test.ts": jsFile,
  });
  host.runs.set(p.id, [
    { id: "u", name: "unit", command: "go test ./..." },
    { id: "s", name: "server", command: "go run ./cmd/server" },
  ]);
  host.tests.results = [
    { package: "example.com/m/a", state: "fail", elapsed: 400 },
    { package: "example.com/m/a", test: "TestOK", state: "pass", elapsed: 250, output: "=== RUN   TestOK\n" },
    { package: "example.com/m/a", test: "TestTable", state: "fail", elapsed: 10 },
    { package: "example.com/m/a", test: "TestTable/empty", state: "fail", output: "    a_test.go:12: got 1, want 2\n" },
    { package: "example.com/m/a", test: "TestTable/full", state: "pass" },
    { package: "example.com/m/a", test: "TestLater", state: "skip" },
    { package: "example.com/m/b", state: "fail", output: "b/b.go:3:2: undefined: x\n" },
  ];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { app, host, p };
}

test("a go test configuration runs into a tree, and a failure's file opens at its line", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  const [unit, server] = app.state.runs;
  assert.equal(whyNoTests(unit!), undefined);
  assert.ok(whyNoTests(server!));
  const opened: unknown[] = [];
  const realOpen = app.open.bind(app);
  app.open = ((tab: Parameters<Controller["open"]>[0]) => (opened.push(tab), realOpen(tab))) as typeof app.open;
  await app.desk.tests.start(unit!);
  assert.ok(app.paneShown("tests"));
  await until(() => app.desk.tests.store.get().summary?.state === "done");
  assert.equal(countsText(app.desk.tests.store.get().summary), "2 passed, 2 failed, 1 skipped");
  const view = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll("[aria-label=Tests] li button")].map((b) => b.textContent!.replace(/\s+/g, " ").trim());
  await until(() => rows().length === 8);
  assert.deepEqual(rows(), ["All output", "✗failed: example.com/m/a400 ms", "✓passed: TestOK250 ms", "✗failed: TestTable10 ms", "✗failed: empty", "✓passed: full", "–skipped: TestLater", "✗failed: example.com/m/b"]);
  // One Tab stop, and Down moves to the next test.
  const nodes = [...view.root.querySelectorAll<HTMLButtonElement>(".tests-node")];
  assert.deepEqual(nodes.map((n) => n.getAttribute("tabindex")).filter((x) => x === "0").length, 1);
  nodes[1]!.focus();
  await settled(() => nodes[1]!.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true, cancelable: true })));
  assert.ok(document.activeElement === nodes[2], "Down did not move to the next test");
  await settled(() => (view.root.querySelectorAll<HTMLButtonElement>("[aria-label=Tests] li button")[4]!).click());
  await until(() => !!view.root.querySelector("[aria-label=Output] a"));
  const link = view.root.querySelector<HTMLAnchorElement>("[aria-label=Output] a")!;
  assert.equal(link.textContent, "a_test.go:12");
  await settled(() => link.click());
  assert.deepEqual(opened.at(-1), { kind: "file", path: "a/a_test.go", checkout: "", line: 12 });
  assert.equal(host.tests.started.length, 1);
});

test("Rerun failed runs only the failed rows and the package that did not build, and passed tests can be hidden", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  await app.desk.tests.start(app.state.runs[0]!);
  await until(() => app.desk.tests.store.get().summary?.state === "done");
  const nodes = app.desk.tests.store.get().tree!.nodes;
  assert.deepEqual(failedPicks(nodes), [{ package: "example.com/m/a", test: "TestTable/empty" }, { package: "example.com/m/b" }]);
  assert.deepEqual(listed(nodes, false).map((x) => [x.node.test ?? x.node.package, x.depth]), [["example.com/m/a", 0], ["TestTable", 1], ["TestTable/empty", 2], ["TestLater", 1], ["example.com/m/b", 0]]);
  await app.desk.tests.rerunFailed();
  await until(() => host.tests.started.length === 2 && app.desk.tests.store.get().summary?.state === "done");
  assert.deepEqual(host.tests.started[1], { config: "u", only: [{ package: "example.com/m/a", test: "TestTable/empty" }, { package: "example.com/m/b" }] });
  assert.deepEqual(app.desk.tests.store.get().tree!.nodes.map((n) => n.test ?? n.package), ["example.com/m/a", "TestTable", "TestTable/empty", "example.com/m/b"]);
});

test("History lists the earlier runs, each with what failed newly, what was fixed and the slowest tests", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  const entry = (run: string, failed: string[], over: object = {}) => ({
    summary: { projectId: "", run, state: "done", title: "unit", counts: { passed: 3, failed: failed.length, skipped: 0, running: 0 }, exitCode: failed.length ? 1 : 0 },
    config: "u",
    started: "2026-12-12T09:30:00Z",
    elapsed: 2500,
    failed: failed.map((test) => ({ package: "example.com/m/a", test })),
    slowest: [{ package: "example.com/m/a", test: "TestSlow", elapsed: 1200 }],
    ...over,
  });
  host.tests.history = [entry("r3", ["TestNew", "TestOld"]), entry("r2", ["TestOld", "TestGone"]), entry("r1", [], { config: undefined, summary: { projectId: "", run: "r1", state: "done", title: "TestOne", counts: { passed: 1, failed: 0, skipped: 0, running: 0 } } })];
  const dock = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => dock.unmount());
  const history = [...dock.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "History")!;
  await settled(() => history.click());
  assert.equal(history.getAttribute("aria-pressed"), "true");
  await until(() => dock.root.querySelectorAll(".tests-history li").length === 3);
  const [newest, before] = [...dock.root.querySelectorAll(".tests-history li")].map((li) => li.textContent!);
  assert.match(newest!, /took 2\.50 s/);
  assert.match(newest!, /3 passed, 2 failed/);
  assert.match(newest!, /Newly failing: TestNew/);
  assert.match(newest!, /Fixed: TestGone/);
  assert.match(newest!, /Failed: TestNew, TestOld/);
  assert.match(newest!, /Slowest: TestSlow 1\.20 s/);
  assert.doesNotMatch(before!, /Newly failing|Fixed/);
  await settled(() => history.click());
  assert.ok(dock.root.querySelector(".tests-history") === null);
});

test("History that could not be read offers Try again, which reads it", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.failing.add("tests.history");
  const dock = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => dock.unmount());
  const named = (label: string) => [...dock.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === label);
  await settled(() => named("History")!.click());
  await until(() => dock.root.textContent!.includes("The earlier runs could not be read."));
  host.failing.delete("tests.history");
  await settled(() => named("Try again")!.click());
  await until(() => dock.root.textContent!.includes("No test run has ended yet."));
});

test("a run of the history is compared with the run before it of the same configuration only", () => {
  const e = (config: string | undefined, title: string, failed: string[]) => ({ summary: { projectId: "", run: title + failed.join(), state: "done", title, counts: { passed: 0, failed: 0, skipped: 0, running: 0 } }, ...(config && { config }), started: "", elapsed: 0, failed: failed.map((test) => ({ package: "p", test })), slowest: [] });
  const runs = [e("u", "unit", ["A"]), e(undefined, "TestA", ["B"]), e("v", "other", ["C"]), e("u", "unit", ["C"])];
  assert.deepEqual(historyDiff(runs, 0), { newly: [{ package: "p", test: "A" }], fixed: [{ package: "p", test: "C" }] });
  assert.deepEqual(historyDiff(runs, 1), { newly: [], fixed: [] });
});

test("with Rerun on save, saving a file runs the latest run again, once for saves close together", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  const dock = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => dock.unmount());
  const ref = { projectId: p.id, checkout: "", path: "main.go" };
  await app.buffers.open(ref);
  const save = async (text: string) => (app.buffers.edit(fileKey(ref), text), assert.ok(await app.save(fileKey(ref))));
  await save("package main // 1");
  await app.desk.tests.start(app.state.runs[0]!);
  await until(() => app.desk.tests.store.get().summary?.state === "done");
  await save("package main // 2");
  await new Promise((r) => setTimeout(r, 600));
  assert.equal(host.tests.started.length, 1, "ran again with Rerun on save off");
  const box = [...dock.root.querySelectorAll<HTMLLabelElement>("label")].find((l) => l.textContent!.includes("Rerun on save"))!.querySelector("input")!;
  await settled(() => box.click());
  await until(() => !!app.project?.rerunOnSave);
  assert.equal(host.projects.find((x) => x.id === p.id)!.rerunOnSave, true, "the host keeps it for the project");
  await save("package main // 3");
  await save("package main // 4");
  await until(() => host.tests.started.length === 2);
  assert.deepEqual(host.tests.started[1], { config: "u" });
  await new Promise((r) => setTimeout(r, 600));
  assert.equal(host.tests.started.length, 2, "two saves close together ran it twice");
});

test("a run can be stopped, and what was running shows as stopped", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.tests.hang = true;
  await app.desk.tests.start(app.state.runs[0]!);
  await until(() => app.desk.tests.store.get().summary?.counts.running === 5);
  await app.desk.tests.stop();
  await until(() => app.desk.tests.store.get().summary?.state === "stopped");
  assert.ok(app.desk.tests.store.get().tree!.nodes.every((n) => n.state === "stopped"));
  assert.match(countsText(app.desk.tests.store.get().summary), /^Stopped\./);
});

test("a test file has a run mark beside each test function, which runs or debugs that test", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a/a_test.go", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const marks = [...view.root.querySelectorAll(".cm-tests .cm-gutterElement:not([style*=hidden]) .cm-test-run")];
  assert.deepEqual(marks.map((m) => m.getAttribute("title")), ["Run or debug TestOK", "Run or debug TestTable"]);
  marks[1]!.dispatchEvent(new window.MouseEvent("mousedown", { bubbles: true, button: 0 }) as unknown as Event);
  await until(() => !!view.root.querySelector("[role=menu]"));
  const items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  assert.deepEqual(items.map((i) => i.textContent), ["Run TestTable", "Debug TestTable"]);
  await settled(() => items[0]!.click());
  await until(() => app.desk.tests.store.get().summary?.state === "done");
  assert.deepEqual(host.tests.started[0], { dir: "a", only: [{ package: "", test: "TestTable" }] });
  assert.deepEqual(app.desk.tests.store.get().tree!.nodes.map((n) => n.test ?? n.package), ["example.com/m/a", "TestTable", "TestTable/empty", "TestTable/full"]);

  // Ctrl+Shift+F9 debugs the test the caret is in.
  const editor = EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!;
  await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.line(10).from } }));
  const key = new KeyboardEvent("keydown", { code: "F9", key: "F9", ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true });
  Object.defineProperty(key, "getModifierState", { value: () => false });
  await settled(() => editor.contentDOM.dispatchEvent(key));
  await until(() => host.debug.tested.length === 1);
  assert.deepEqual(host.debug.tested[0], { dir: "a", test: "TestTable" });
  await until(() => app.state.dockTerms.some((x) => x.title === "Debug: TestTable"));
});

test("a run mark runs in its file's checkout, not the window's", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  const tree = "/work/orchard-feature";
  for (const [path, method] of [["a/a_test.go", "tests.startOne"], ["cmd/tool/main.go", "runs.start"]] as const) {
    const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path, checkout: tree } })));
    await until(() => !!view.root.querySelector(".cm-tests .cm-test-run"));
    const mark = view.root.querySelector(".cm-tests .cm-gutterElement:not([style*=hidden]) .cm-test-run")!;
    mark.dispatchEvent(new window.MouseEvent("mousedown", { bubbles: true, button: 0 }) as unknown as Event);
    await until(() => !!view.root.querySelector("[role=menu]"));
    await settled(() => view.root.querySelector<HTMLElement>("[role=menuitem]")!.click());
    await until(() => host.calls.some((c) => c.method === method));
    assert.equal(host.calls.findLast((c) => c.method === method)!.params.checkout, tree, `${path} ran in the window's checkout`);
    view.unmount();
  }
});

test("a watching window has no run marks and no test runner", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t, "watch");
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a/a_test.go", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  assert.ok(view.root.querySelector(".cm-tests") === null);
  assert.equal(app.desk.tests.store.get().tree, undefined);
});

test("which lines declare tests, and which test the caret is in", () => {
  assert.equal(testFuncOf("func TestParse(t *testing.T) {"), "TestParse");
  assert.equal(testFuncOf("func ExampleParse() {"), "ExampleParse");
  assert.equal(testFuncOf("func FuzzParse(f *testing.F) {"), "FuzzParse");
  assert.equal(testFuncOf("func TestMain(m *testing.M) {"), undefined);
  assert.equal(testFuncOf("func (s *Suite) TestX(t *testing.T) {"), undefined);
  assert.equal(testFuncOf("func helper() {"), undefined);
  const at = (line: number) => {
    const s = EditorState.create({ doc: testFile });
    return testAtCaret(s.update({ selection: { anchor: s.doc.line(line).from } }).state, goTests);
  };
  assert.deepEqual(at(10), ["TestTable"]);
  assert.deepEqual(at(5), ["TestOK"]);
  assert.equal(at(7), undefined);
  assert.equal(at(1), undefined);
});

test("the files and lines a test's output names, within the checkout", () => {
  const text = "    a_test.go:12: got 1\n./b/b.go:3:2: undefined\n../../x.go:1: out\n/abs/c.go:4: abs\nsee notgo.txt:3";
  assert.deepEqual(
    places(text, "pkg/a", "pkg").map((p) => [text.slice(p.from, p.to), p.path, p.line]),
    [["a_test.go:12", "pkg/a/a_test.go", 12], ["./b/b.go:3:2", "pkg/b/b.go", 3]],
  );
  assert.deepEqual(places("x_test.go:3: no package folder", undefined, ""), []);
  assert.equal(elapsedText(250), "250 ms");
  assert.equal(elapsedText(1500), "1.50 s");
  assert.equal(countsText(undefined).startsWith("No tests have run."), true);
});

test("go test, node --test and vitest commands run in the test runner, and nothing else", () => {
  for (const command of ["go test ./...", "node --test", "node --import tsx --test test/", "vitest", "npx vitest run src", "pnpm exec vitest", "npm exec -- vitest"]) {
    assert.equal(whyNoTests({ command }), undefined, command);
  }
  for (const command of ["go build ./...", "node app.js", "npm test", "npx vitest bench", "npx jest", "vitestx"]) {
    assert.ok(whyNoTests({ command }), command);
  }
  const summary = { projectId: "p", run: "r", state: "done", counts: { passed: 2, failed: 0, skipped: 0, running: 0 }, exitCode: 1 };
  assert.equal(countsText({ ...summary, kind: "vitest" }), "2 passed. vitest ended with exit code 1");
  assert.equal(countsText(summary), "2 passed. go test ended with exit code 1");
});

test("a coverage run marks the lines of its files in the editor, lists each package's and file's share, and can be hidden", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.tests.coverage = {
    files: [
      { path: "a/a_test.go", package: "example.com/m/a", covered: 3, total: 4, spans: [{ from: 5, to: 5, state: "covered" }, { from: 9, to: 10, state: "partial" }, { from: 13, to: 13, state: "missed" }] },
      { path: "a/b.go", package: "example.com/m/a", covered: 0, total: 0, spans: [] },
    ],
  };
  const [unit] = app.state.runs;
  await app.desk.tests.start(unit!, undefined, true);
  assert.deepEqual(host.tests.started[0], { config: "u", coverage: true });
  await until(() => app.desk.tests.store.get().coverage !== undefined);

  const file = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "a/a_test.go", checkout: "" } })));
  t.after(() => file.unmount());
  const bars = () => [...file.root.querySelectorAll(".cm-coverage .cm-cover")].map((m) => m.getAttribute("title"));
  await until(() => bars().length === 4);
  assert.deepEqual(bars(), ["Covered by the tests", "Partly covered by the tests", "Partly covered by the tests", "Not covered by the tests"]);

  const dock = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => dock.unmount());
  // Said in the live status once the run has ended, for a screen reader.
  assert.match(dock.root.querySelector(".debug-state")!.textContent!, /Coverage 75\.0% of statements\.$/);
  const item = [...dock.root.querySelectorAll<HTMLButtonElement>(".tests-node")].find((b) => b.textContent!.startsWith("Coverage"))!;
  assert.equal(item.textContent, "Coverage75.0%");
  await settled(() => item.click());
  const cells = () => [...dock.root.querySelectorAll(".tests-coverage tbody tr")].map((r) => r.textContent!.replace(/\s+/g, " ").trim());
  assert.deepEqual(cells(), ["example.com/m/a75.0%", "a_test.go75.0% (3 of 4)", "b.goNo statements (0 of 0)"]);

  // Hidden, the marks go; a rerun of the coverage run measures it again.
  const show = [...dock.root.querySelectorAll<HTMLInputElement>("input[type=checkbox]")].find((c) => c.parentElement!.textContent!.includes("coverage"))!;
  await settled(() => show.click());
  await until(() => bars().length === 0);
  await app.desk.tests.rerun();
  await until(() => host.tests.started.length === 2);
  assert.deepEqual(host.tests.started[1], { config: "u", coverage: true });
});

test("coverage is offered for go test and vitest, and counted by package", () => {
  assert.equal(whyNoCoverage({ command: "go test ./..." }), undefined);
  assert.equal(whyNoCoverage({ command: "npx vitest" }), undefined);
  assert.ok(whyNoCoverage({ command: "node --test" }));
  assert.ok(whyNoCoverage({ command: "go run ." }));
  const f = (path: string, pkg: string, covered: number, total: number) => ({ path, package: pkg, covered, total, spans: [] });
  assert.deepEqual(
    byPackage([f("a/x.go", "a", 1, 2), f("b/y.go", "b", 0, 3), f("a/z.go", "a", 2, 2)]).map((p) => [p.pkg, p.covered, p.total, p.files.length]),
    [["a", 3, 4, 2], ["b", 0, 3, 1]],
  );
});

test("which lines of a Go program and a JavaScript test file can run", () => {
  assert.deepEqual(goMain(["package main", "", "func helper() {}", "func main() {"]), [{ line: 3, name: undefined }, { line: 4, name: ["main"] }]);
  assert.deepEqual(goMain(["package lib", "func main() {"]), [{ line: 2, name: undefined }], "func main runs only in package main");
  assert.deepEqual(goMain(["//go:build ignore", "", "package main", "func main() {"]), [{ line: 4, name: undefined }], "go run . does not build a file built only by name");
  assert.deepEqual(goMain(["//go:build linux", "package main", "func main() {"]), [{ line: 3, name: ["main"] }]);
  assert.deepEqual(
    jsTests(jsFile.split("\n")).map((f) => [f.line, f.name?.join(" > ")]),
    [[2, undefined], [3, "math > adds (a + b)"], [4, undefined], [5, undefined], [7, "math > subtracts"], [9, "alone"]],
    "a suite named with ${} hides the names under it",
  );
  assert.deepEqual(jsTests(['it("a \\" b", f)']), [{ line: 1, name: undefined }], "a name with an escape is not read");
  assert.deepEqual(jsTests(['it("adds " + n, () => eq(f("x"), 1));']), [{ line: 1, name: undefined }], "a name the file builds is not read");
  for (const suite of ["describe.each([1, 2])(\"with %i\", () => {", "describe.concurrent.skip(\"x\", () => {", "describe(Parser, () => {"]) {
    assert.deepEqual(jsTests([suite, '  it("works", () => {});', "});", 'it("alone", () => {});']).map((f) => f.name), [undefined, undefined, ["alone"]], `${suite} hides the names under it`);
  }
  assert.deepEqual(jsTests(['it.each([1])("takes %i", () => {', "  x();", "});"]), [{ line: 1, name: undefined }], "a test called through each has a line without a name");
  const names = (lines: string[]) => jsTests(lines).map((f) => f.name?.join(" > "));
  assert.deepEqual(names(['describe("math", () => {', 'it("adds", () => {});', "});", 'it("alone", () => {});']), [undefined, "math > adds", "alone"], "a suite holds its body however it is indented");
  assert.deepEqual(names(['describe("a", () => { it("x", () => {}); });', '  it("b", () => {});']), [undefined, "b"], "a suite on one line ends with it");
  assert.deepEqual(
    names(['describe("p", () => {', "  const r = /[)}]/g;", '  const s = "})";', "  // })", "  /* }) */", '  it("q", () => {});', "});"]),
    [undefined, "p > q"],
    "brackets in a regular expression, a string or a comment are not counted",
  );
  assert.deepEqual(
    names(['describe("t", () => {', "  const x = `${ {a: 1}.a })`;", "  const y = `", "  }) `;", '  it("u", () => {});', "});", 'it("v", () => {});']),
    [undefined, "t > u", "v"],
    "nor the text of a template, though its ${} is",
  );
  assert.deepEqual(names(['describe("d", () => {', "  const half = a / 2;", "  const q = (b) / (c);", '  it("e", () => {});', "});"]), [undefined, "d > e"], "a division is not a regular expression");
  assert.ok(isJsTest("src/parse.test.ts") && isJsTest("test/util.js") && isJsTest("a/__tests__/b.tsx") && isJsTest("x_spec.mjs"));
  assert.ok(!isJsTest("src/parse.ts") && !isJsTest("test/data.json"));
  assert.equal(finderOf("a/a_test.go"), goTests);
  assert.equal(finderOf("cmd/x/main.go"), goMain);
  assert.equal(finderOf("README.md"), undefined);

  const runs = [
    { id: "top", name: "top", command: "go run ./cmd/a" },
    { id: "in", name: "in", command: "go run .", folder: "cmd/b" },
    { id: "slash", name: "slash", command: "go run ./cmd/c/" },
    { id: "root", name: "root", command: "go run ." },
    { id: "other", name: "other", command: "go run ./cmd/a extra" },
    { id: "parent", name: "parent", command: "go run ./e", folder: "cmd" },
    { id: "trailing", name: "trailing", command: "go run .", folder: "cmd/f/" },
    { id: "up", name: "up", command: "go run ./../g", folder: "cmd/x" },
  ];
  assert.deepEqual(
    ["cmd/a", "cmd/b", "cmd/c", "", "cmd/d", "cmd/e", "cmd/f", "cmd/g"].map((d) => mainConfig(runs, d)?.id),
    ["top", "in", "slash", "root", undefined, "parent", "trailing", "up"],
    "a configuration that runs the folder's program from anywhere is the folder's",
  );
  assert.deepEqual(newMainConfig("cmd/d"), { id: "", name: "go run cmd/d", command: "go run .", folder: "cmd/d" });
  const js = [
    { id: "go", name: "go", command: "go test ./..." },
    { id: "all", name: "all", command: "node --test" },
    { id: "web", name: "web", command: "npx vitest", folder: "web" },
    { id: "lint", name: "lint", command: "npm run lint", folder: "web" },
  ];
  assert.equal(testConfig(js, "web/src/a.test.ts", jsTests)?.id, "web", "the deepest folder that holds the file");
  assert.equal(testConfig(js, "test/a.test.js", jsTests)?.id, "all");
  assert.equal(testConfig(js.slice(2), "test/a.test.js", jsTests), undefined);
});

test("a JavaScript test's run mark runs it by name in the test runner, with the file's configuration", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "test/math.test.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const marks = () => [...view.root.querySelectorAll(".cm-tests .cm-gutterElement:not([style*=hidden]) .cm-test-run")];
  assert.deepEqual(marks().map((m) => m.getAttribute("title")), ["Run or debug math > adds (a + b)", "Run or debug math > subtracts", "Run or debug alone"]);
  marks()[0]!.dispatchEvent(new window.MouseEvent("mousedown", { bubbles: true, button: 0 }) as unknown as Event);
  await until(() => !!view.root.querySelector("[role=menu]"));
  let items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  assert.deepEqual(items.map((i) => i.textContent), ["Run math > adds (a + b)", "Debug math > adds (a + b)"]);
  await settled(() => items[0]!.click());
  assert.equal(host.tests.started.length, 0, "with no node --test or vitest configuration nothing runs");
  assert.equal(app.state.toast?.text, "To run this test, add a node --test or vitest run configuration.");

  await app.desk.runs.save({ id: "", name: "unit", command: "npx vitest" });
  await until(() => app.state.runs.some((r) => r.command === "npx vitest"));
  marks()[0]!.dispatchEvent(new window.MouseEvent("mousedown", { bubbles: true, button: 0 }) as unknown as Event);
  await until(() => !!view.root.querySelector("[role=menu]"));
  items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  await settled(() => items[0]!.click());
  await until(() => host.tests.started.length === 1);
  const vitest = host.runs.get(p.id)!.find((r) => r.command === "npx vitest")!;
  assert.deepEqual(host.tests.started[0], { config: vitest.id, only: [{ package: "test/math.test.ts", test: "math > adds (a + b)", name: ["math", "adds (a + b)"] }] });
});

test("func main's run mark runs the folder's go run configuration, made first if there is none", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "cmd/tool/main.go", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  const marks = [...view.root.querySelectorAll(".cm-tests .cm-gutterElement:not([style*=hidden]) .cm-test-run")];
  assert.deepEqual(marks.map((m) => m.getAttribute("title")), ["Run or debug main"]);
  marks[0]!.dispatchEvent(new window.MouseEvent("mousedown", { bubbles: true, button: 0 }) as unknown as Event);
  await until(() => !!view.root.querySelector("[role=menu]"));
  const items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")];
  assert.deepEqual(items.map((i) => i.textContent), ["Run go run cmd/tool", "Debug go run cmd/tool"]);
  await settled(() => items[0]!.click());
  await until(() => host.calls.some((c) => c.method === "runs.start"));
  assert.deepEqual(host.runs.get(p.id)!.at(-1), { id: host.runs.get(p.id)!.at(-1)!.id, name: "go run cmd/tool", command: "go run .", folder: "cmd/tool" });
  assert.equal(host.calls.find((c) => c.method === "runs.start")!.params.id, host.runs.get(p.id)!.at(-1)!.id);
  assert.equal(host.calls.filter((c) => c.method === "runs.save").length, 1);
});

test("func main's run mark used twice quickly makes the folder's configuration once", async () => {
  const configs: RunConfig[] = [];
  let saves = 0;
  const started: string[] = [];
  const w: RunWindow = {
    tests: { startOne: async () => {}, start: async () => {} } as unknown as RunWindow["tests"],
    debug: { startTest: async () => {}, startJSTest: async () => {}, start: async () => {} },
    runs: {
      // The configuration is listed only once the save and the reload are done.
      save: async (r) => {
        saves++;
        await new Promise((done) => setTimeout(done, 20));
        configs.push({ ...r, id: `c${saves}` });
      },
      start: async (r) => void started.push(r.id),
    },
    configs: () => configs,
    attempt: async (action) => (await action(), true),
    say: () => {},
    showRuns: () => {},
  };
  const marks = runActions(w, "cmd/tool/main.go")!;
  marks.run(["main"], "run");
  marks.run(["main"], "run");
  await until(() => started.length === 2);
  assert.equal(saves, 1);
  assert.deepEqual(started, ["c1", "c1"]);
});

test("a file's run marks are found again when what finds them changes, as when it is renamed", async (t) => {
  const marks = new Compartment();
  const by = (find: typeof goMain) => testMarks({ find, run: () => {}, menu: () => {} });
  const parent = document.createElement("div");
  document.body.appendChild(parent);
  const view = new EditorView({ state: EditorState.create({ doc: "package main\n\nfunc main() {}\n", extensions: [marks.of(by(goMain))] }), parent });
  t.after(() => (view.destroy(), parent.remove()));
  const titles = () => [...parent.querySelectorAll(".cm-tests .cm-test-run")].map((m) => m.getAttribute("title")).filter(Boolean);
  assert.deepEqual(titles(), ["Run or debug main"]);
  // main.go becomes main_test.go: func main is not a test.
  view.dispatch({ effects: marks.reconfigure(by(goTests)) });
  assert.deepEqual(titles(), []);
});

test("pytest's test functions and Test classes have run marks, named as their node ids are", () => {
  const file = [
    "import pytest",
    "def test_add():",
    "def helper():",
    "class TestDiv:",
    "    def test_by_zero(self):",
    "    def setup_method(self):",
    "    class TestInner:",
    "        async def test_deep(self):",
    "class Helper:",
    "    def test_hidden(self):",
    "async def test_io():",
  ];
  assert.deepEqual(
    pyTests(file).map((f) => [f.line, f.name?.join("::")]),
    [[2, "test_add"], [3, undefined], [4, "TestDiv"], [5, "TestDiv::test_by_zero"], [6, undefined], [7, "TestDiv::TestInner"], [8, "TestDiv::TestInner::test_deep"], [9, undefined], [10, undefined], [11, "test_io"]],
  );
  assert.ok(isPyTest("tests/test_math.py") && isPyTest("math_test.py") && !isPyTest("tests/conftest.py") && !isPyTest("test_data.json"));
  assert.equal(finderOf("tests/test_math.py"), pyTests);
  const runs = [
    { id: "js", name: "js", command: "npx vitest" },
    { id: "py", name: "py", command: "python -m pytest -q" },
    { id: "sub", name: "sub", command: "pytest", folder: "svc" },
  ];
  assert.equal(testConfig(runs, "tests/test_a.py", pyTests)?.id, "py");
  assert.equal(testConfig(runs, "svc/tests/test_a.py", pyTests)?.id, "sub");
  assert.equal(testConfig(runs, "a.test.ts", jsTests)?.id, "js", "a pytest configuration does not run JavaScript");
  assert.equal(whyNoTests({ command: "python3 -m pytest" }), undefined);
  assert.ok(whyNoCoverage({ command: "pytest" }), "pytest has no coverage run");

  const started: unknown[] = [];
  const said: string[] = [];
  const w = {
    tests: { start: async (run: { id: string }, only?: unknown) => void started.push([run.id, only]), startOne: async () => {} },
    debug: { startTest: async () => {}, startJSTest: async () => {}, start: async () => {} },
    runs: { start: async () => {}, save: async () => {} },
    configs: () => runs,
    attempt: async (a: () => Promise<unknown>) => (await a(), true),
    say: (text: string) => void said.push(text),
    showRuns: () => {},
  };
  const a = runActions(w, "tests/test_math.py")!;
  assert.deepEqual(a.items(["TestDiv", "test_by_zero"]).map((i) => i.label), ["Run TestDiv > test_by_zero"]);
  a.run(["TestDiv", "test_by_zero"], "run");
  assert.deepEqual(started, [["py", [{ package: "tests/test_math.py", test: "TestDiv::test_by_zero", name: ["TestDiv", "test_by_zero"] }]]]);
  runActions({ ...w, configs: () => [runs[0]!] }, "tests/test_math.py")!.run(["test_add"], "run");
  assert.deepEqual(said, ["To run this test, add a pytest run configuration."]);
});

test("a JavaScript test's mark debugs it as its node --test or vitest configuration runs it", () => {
  const runs = [
    { id: "unit", name: "unit", command: "node --test" },
    { id: "web", name: "web", command: "npx vitest", folder: "web" },
  ];
  const debugged: unknown[] = [];
  const said: string[] = [];
  const w: RunWindow = {
    tests: { start: async () => {}, startOne: async () => {} } as unknown as RunWindow["tests"],
    debug: { startTest: async () => {}, startJSTest: async (run, file, name) => void debugged.push([run.id, file, name]), start: async () => {} },
    runs: { start: async () => {}, save: async () => {} },
    configs: () => runs,
    attempt: async (a) => (await a(), true),
    say: (text) => void said.push(text),
    showRuns: () => {},
  };
  const a = runActions(w, "web/src/sum.test.ts")!;
  assert.deepEqual(a.items(["sums", "adds one"]).map((i) => i.label), ["Run sums > adds one", "Debug sums > adds one"]);
  a.items(["sums", "adds one"])[1]!.run();
  assert.deepEqual(debugged, [["web", "web/src/sum.test.ts", ["sums", "adds one"]]]);
  runActions({ ...w, configs: () => [] }, "src/sum.test.ts")!.run(["adds"], "debug");
  assert.deepEqual(said, ["To debug this test, add a node --test or vitest run configuration."]);
  assert.deepEqual(runActions(w, "tests/test_math.py")!.items(["test_add"]).map((i) => i.label), ["Run test_add"], "a Python test is not debugged");
});

test("before any run the Tests view opens Run configurations, and its boxes are the shared ones, with a reason when off", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t, "watch");
  const dock = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => dock.unmount());
  const open = () => [...dock.root.querySelectorAll("button")].find((b) => b.textContent === "Run configurations");
  await until(() => !!open());
  await settled(() => open()!.click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "runs")));
  const rerun = [...dock.root.querySelectorAll<HTMLLabelElement>("label.check")].find((l) => l.textContent === "Rerun on save")!;
  assert.ok(rerun, "Rerun on save is the shared box");
  assert.ok(isOff(rerun.querySelector("input")!));
  assert.equal(rerun.title, app.whyReadOnly);
});

test("a test's menu runs it again, finds where it is written and copies its name", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const written = clipboard(t, async () => "");
  const summary = { projectId: "p", run: "r1", state: "done", counts: { passed: 0, failed: 1, skipped: 0, running: 0 }, title: "unit" };
  const tree: TestTree = { summary, folder: "", nodes: [
    { id: 1, package: "example.com/m/a", name: "example.com/m/a", state: "fail" },
    { id: 2, parent: 1, package: "example.com/m/a", test: "TestSubmit/empty", name: "empty", state: "fail" },
  ] };
  app.desk.tests.store.set({ summary, tree });
  const reruns: unknown[] = [];
  app.desk.tests.rerun = (async (picks: unknown) => void reruns.push(picks)) as typeof app.desk.tests.rerun;
  const view = await mount(h(App.Provider, { value: app }, h(TestsDock, {})));
  t.after(() => view.unmount());
  const item = async (label: string) => {
    const row = [...view.root.querySelectorAll(".tests-node")].find((b) => b.textContent?.includes("empty"))!.closest("li")!;
    await settled(() => row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
    await settled(() => [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith(label))!.click());
  };
  await item("Run again");
  assert.equal(reruns.length, 1);
  await item("Go to the test");
  assert.deepEqual(app.state.command, { chip: "Symbols", query: "TestSubmit" }, "the function a subtest is in");
  await item("Copy name");
  await until(() => written.length === 1);
  assert.equal(written[0], "TestSubmit/empty");
});

test("typing in a long file moves its run marks and finds them again once typing pauses, not at each key", { timeout: 20000 }, async () => {
  let reads = 0;
  const find = (lines: Iterable<string>) => (reads++, goTests(lines));
  const text = Array.from({ length: findAtOnceLines + 1000 }, (_, i) => (i % 100 === 0 ? `func TestN${i}(t *testing.T) {` : "\tx := 1")).join("\n");
  const view = new EditorView({ state: EditorState.create({ doc: text, extensions: testMarks({ find, run: () => {}, menu: () => {} }) }), parent: document.body });
  reads = 0;
  for (let i = 0; i < 20; i++) view.dispatch({ changes: { from: 0, insert: "\n" } });
  assert.equal(reads, 0, "no keystroke reads every line");
  // A test written now has its mark once typing pauses.
  view.dispatch({ changes: { from: 0, insert: "func TestNew(t *testing.T) {\n" } });
  await new Promise((r) => setTimeout(r, findAgainMs + 100));
  assert.equal(reads, 1);
  assert.deepEqual(testAtCaret(view.state, goTests), ["TestNew"]);
  view.destroy();
  // A short file is read at once, as before.
  reads = 0;
  const short = new EditorView({ state: EditorState.create({ doc: "func TestA(t *testing.T) {\n}", extensions: testMarks({ find, run: () => {}, menu: () => {} }) }), parent: document.body });
  reads = 0;
  short.dispatch({ changes: { from: 0, insert: "\n" } });
  assert.equal(reads, 1);
  short.destroy();
});
