// The TODO view: the items by file, opening one, and searching again when
// files change.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ResultsDock } from "../src/editor/lsp/Results.tsx";
import { DockArea, PaneLayer } from "../src/dock/Panes.tsx";
import { inScope, todoWords } from "../src/todo/model.ts";
import { byFile } from "../src/files/byfile.ts";
import { focusResultsSoon } from "../src/app/dockfocus.ts";
import { fakeDesk } from "./fakedesk.ts";
import { button, mount, settled, until } from "./dom.ts";

test("items are grouped by file, files and lines in order, and the words are split at spaces and commas", () => {
  const hit = (path: string, line: number) => ({ path, line, col: 1, text: "" });
  assert.deepEqual(
    byFile([hit("b.go", 9), hit("a.go", 3), hit("b.go", 2)]).map((f) => [f.path, f.items.map((i) => i.line)]),
    [["a.go", [3]], ["b.go", [2, 9]]],
  );
  assert.deepEqual(todoWords(" TODO, FIXME  NOTE,,"), ["TODO", "FIXME", "NOTE"]);
});

test("the view lists the checkout's items, opens one at its line, and follows changes on disk", { timeout: 20000 }, async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  host.files.get(p.id)!.set("main.go", { text: "package main\n\n// TODO: name this\nvar s = \"TODO in a string\"\n", version: 1 });
  host.files.get(p.id)!.set("run.py", { text: "# FIXME slow\n", version: 1 });
  app.showDock("todo");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("2 items in 2 files"));
  const said = () => view.root.querySelector(".lsp-results [role=status]")?.textContent;
  assert.equal(said(), "2 items in 2 files.");
  assert.match(view.root.textContent!, /main\.go3\/\/ TODO: name this/);

  const row = [...view.root.querySelectorAll("button.lsp-row")].find((b) => b.textContent!.includes("FIXME")) as HTMLButtonElement;
  await settled(() => row.click());
  assert.deepEqual(app.activeTab(), { kind: "file", path: "run.py", checkout: "", line: 1, col: 3 });

  host.files.get(p.id)!.set("run.py", { text: "print(1)\n", version: 2 });
  host.emit("files.changed", { projectId: p.id, checkout: "", paths: ["run.py"] });
  await until(() => view.root.textContent!.includes("1 item in 1 file"));
  assert.equal(said(), "1 item in 1 file.");
});

test("TODO from the search box puts the focus on the view's tab, after the search box has given it back", { timeout: 20000 }, async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  // In its place, as the window draws it: the focus is looked for in the Problems pane.
  const view = await mount(h(App.Provider, { value: app }, [h(DockArea, { area: "bottom" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  const before = document.createElement("button");
  document.body.append(before);
  t.after(() => before.remove());
  app.showDock("todo");
  focusResultsSoon();
  // The search box gives the focus back to what opened it in the next frame.
  requestAnimationFrame(() => before.focus());
  const tab = () => view.root.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
  await until(() => document.activeElement === tab());
  assert.equal(tab()?.textContent, "TODO");
});

test("the view catches up while files keep changing, without waiting for them to stop", { timeout: 20000 }, async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  host.files.get(p.id)!.set("main.go", { text: "// TODO: one\n", version: 1 });
  app.showDock("todo");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("1 item in 1 file"));
  host.files.get(p.id)!.set("main.go", { text: "// TODO: one\n// TODO: two\n", version: 2 });
  // A session writes a log every 200 ms, faster than the view waits for quiet.
  let seen = false;
  for (let i = 0; i < 15 && !seen; i++) {
    host.emit("files.changed", { projectId: p.id, checkout: "", paths: ["run.log"] });
    await new Promise((r) => setTimeout(r, 200));
    seen = view.root.textContent!.includes("2 items in 1 file");
  }
  assert.ok(seen, "the view still shows the items from before the writing began");
});

test("the view lists the items of the project, the file on screen, or the changed files", { timeout: 20000 }, async (t) => {
  assert.deepEqual(inScope([{ path: "a" }, { path: "b" }], "file", "b", new Set()), [{ path: "b" }]);
  assert.deepEqual(inScope([{ path: "a" }, { path: "b" }], "changed", undefined, new Set(["a"])), [{ path: "a" }]);
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  host.files.get(p.id)!.set("main.go", { text: "// TODO: one\n", version: 1 });
  host.files.get(p.id)!.set("run.py", { text: "# TODO two\n", version: 1 });
  host.changes.set(p.id, [{ path: "run.py", status: "M" } as never]);
  await settled(() => app.refreshStatus());
  await settled(() => app.openFile("main.go"));
  app.showDock("todo");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("2 items in 2 files"));
  const pick = (label: string) => settled(() => [...view.root.querySelectorAll<HTMLButtonElement>('[aria-label="Show TODO items of"] button')].find((b) => b.textContent === label)!.click());
  await pick("Current file");
  assert.match(view.root.textContent!, /1 item in 1 file/);
  assert.match(view.root.textContent!, /main\.go/);
  await pick("Changed files");
  assert.match(view.root.textContent!, /run\.py/);
  assert.doesNotMatch(view.root.textContent!, /main\.go/);
  await settled(() => app.close(app.activeTabId()!));
  await pick("Current file");
  assert.match(view.root.textContent!, /No TODO items in the current file/);
  await settled(() => button(view.root, "Show the whole project").click());
  assert.equal(app.state.todoScope, "project");
  await until(() => view.root.textContent!.includes("2 items in 2 files"));
});

test("the TODO view narrows a long list by words of the items or their files, and says when none match", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  host.files.get(p.id)!.set("main.go", { text: "// TODO: one\n// FIXME: two\n", version: 1 });
  host.files.get(p.id)!.set("run.py", { text: "# TODO three\n", version: 1 });
  app.showDock("todo");
  const view = await mount(h(App.Provider, { value: app }, h(ResultsDock, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("3 items in 2 files"));
  const filter = (value: string) =>
    settled(() => {
      const f = [...view.root.querySelectorAll<HTMLInputElement>("input")].find((i) => i.getAttribute("aria-label") === "Filter TODO items" || i.labels?.[0]?.textContent === "Filter TODO items")!;
      f.value = value;
      f.dispatchEvent(new Event("input", { bubbles: true }));
    });
  await filter("fixme");
  assert.match(view.root.textContent!, /1 item in 1 file/);
  await filter("run.py");
  assert.match(view.root.textContent!, /1 item in 1 file/);
  assert.match(view.root.textContent!, /three/);
  await filter("nothing like it");
  assert.match(view.root.textContent!, /No TODO items match the filter\./);
  await settled(() => button(view.root, "Clear filter").click());
  assert.match(view.root.textContent!, /3 items in 2 files/);
});
