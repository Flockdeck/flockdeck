// The debugger in the window: breakpoints in the gutter, a session started
// from a run configuration, the step bar, frames and variables.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { DebugDock, DebugKeys, stateText } from "../src/debug/DebugDock.tsx";
import { whyNoDebug } from "../src/debug/debug.ts";
import { breakpoints } from "../src/editor/breakpoints.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const main = Array.from({ length: 12 }, (_, i) => `line${i + 1}()`).join("\n");

async function setUp(
  t: { after(f: () => unknown): void },
  role: "owner" | "watch" = "owner",
) {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/work/orchard", { "main.go": main });
  host.runs.set(p.id, [
    { id: "r1", name: "server", command: "go run ./cmd/server" },
  ]);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { app, host, p };
}

async function openFile(t: { after(f: () => unknown): void }, app: Controller) {
  const view = await mount(
    h(
      App.Provider,
      { value: app },
      h(FileTab, { tab: { kind: "file", path: "main.go", checkout: "" } }),
    ),
  );
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  return {
    view,
    editor: EditorView.findFromDOM(
      view.root.querySelector<HTMLElement>(".cm-editor")!,
    )!,
  };
}

test(
  "a breakpoint set in the gutter is kept by the host, and Ctrl+F8 clears it",
  { timeout: 20000 },
  async (t) => {
    const { app, host, p } = await setUp(t);
    const { view, editor } = await openFile(t, app);
    const dots = () =>
      view.root.querySelectorAll(
        ".cm-breakpoints .cm-gutterElement:not([style*=hidden]) .cm-breakpoint",
      ).length;
    assert.ok(
      view.root.querySelector(".cm-breakpoints"),
      "no breakpoint gutter",
    );
    // happy-dom lays nothing out, so the gutter's click is sent as the effect it dispatches for line 3.
    await settled(() => editor.dispatch({ effects: breakpoints.toggle.of(3) }));
    await until(
      () => host.debug.breakpoints.get(p.id)?.["main.go"]?.join() === "3",
    );
    assert.equal(dots(), 1);
    await settled(() =>
      editor.dispatch({ selection: { anchor: editor.state.doc.line(3).from } }),
    );
    const ctrlF8 = new KeyboardEvent("keydown", {
      code: "F8",
      key: "F8",
      ctrlKey: true,
      bubbles: true,
      cancelable: true,
    });
    Object.defineProperty(ctrlF8, "getModifierState", { value: () => false });
    await settled(() => editor.contentDOM.dispatchEvent(ctrlF8));
    await until(
      () => (host.debug.breakpoints.get(p.id)?.["main.go"] ?? []).length === 0,
    );
    assert.equal(dots(), 0);
  },
);

test(
  "lines added above a breakpoint move it, and the host is told",
  { timeout: 20000 },
  async (t) => {
    const { app, host, p } = await setUp(t);
    await app.debug.setLines("main.go", [5]);
    const { editor } = await openFile(t, app);
    await until(() => breakpoints.lines(editor.state).join() === "5");
    await settled(() =>
      editor.dispatch({ changes: { from: 0, insert: "a\nb\n" } }),
    );
    await until(
      () => host.debug.breakpoints.get(p.id)?.["main.go"]?.join() === "7",
    );
  },
);

test(
  "a watching window has no breakpoints and offers no debugging",
  { timeout: 20000 },
  async (t) => {
    const { app } = await setUp(t, "watch");
    const { view } = await openFile(t, app);
    assert.equal(view.root.querySelector(".cm-breakpoints"), null);
    assert.equal(app.debug.store.get().status, undefined);
  },
);

test(
  "debugging stops at a breakpoint, shows the frame's line, steps, and ends",
  { timeout: 20000 },
  async (t) => {
    const { app, host, p } = await setUp(t);
    await app.debug.setLines("main.go", [3, 9]);
    const run = app.state.runs[0]!;
    assert.equal(whyNoDebug(run), undefined);
    assert.ok(whyNoDebug({ ...run, command: "npm start" }));
    const opened: unknown[] = [];
    const realOpen = app.open.bind(app);
    app.open = ((tab: Parameters<Controller["open"]>[0]) => (
      opened.push(tab),
      realOpen(tab)
    )) as typeof app.open;
    await app.debug.start(run);
    assert.equal(app.state.dockView, "debug");
    assert.ok(
      app.state.dockTerms.some((x) => x.title === "Debug: server"),
      "the program's terminal is in the dock",
    );
    const at = () => app.debug.store.get();
    await until(() => at().status?.state === "stopped");
    assert.equal(at().frames[0]!.line, 3);
    assert.equal(at().frame, at().frames[0]!.id);
    assert.deepEqual(opened.at(-1), {
      kind: "file",
      path: "main.go",
      checkout: "",
      line: 3,
    });

    await app.debug.step("next");
    await until(
      () => at().status?.state === "stopped" && at().frames[0]?.line === 4,
    );
    await app.debug.step("stepIn");
    await until(() => at().frames[0]?.name === "main.inner");
    await app.debug.step("stepOut");
    await until(
      () => at().frames[0]?.name === "main.main" && at().frames[0]?.line === 5,
    );
    await app.debug.step("continue");
    await until(() => at().frames[0]?.line === 9);
    await app.debug.step("continue");
    await until(() => at().status?.state === "ended");
    assert.equal(stateText(at().status), "Ended with exit code 0");
    assert.equal(host.debug.sessions.get(p.id)?.state.state, "ended");
  },
);

test(
  "the Debug view lists frames and opens variables one level, and an array a page, at a time",
  { timeout: 20000 },
  async (t) => {
    const { app } = await setUp(t);
    await app.debug.setLines("main.go", [2]);
    await app.debug.start(app.state.runs[0]!);
    await until(() => app.debug.store.get().status?.state === "stopped");
    const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
    t.after(() => view.unmount());
    const text = () => view.root.textContent ?? "";
    await until(() => text().includes("items"));
    assert.match(text(), /Stopped at a breakpoint/);
    assert.equal(view.root.querySelectorAll(".debug-frames li").length, 2);
    assert.match(
      text(),
      /proc\.go:250/,
      "a frame outside the checkout names its file",
    );
    const row = (name: string) =>
      [...view.root.querySelectorAll<HTMLButtonElement>(".debug-var")].find(
        (b) => b.textContent?.includes(name),
      )!;
    assert.ok(
      !text().includes("[0]"),
      "an array was read before it was opened",
    );
    await settled(() => row("items").click());
    await until(() => text().includes("[99]"));
    assert.ok(!text().includes("[100]"));
    const more = [
      ...view.root.querySelectorAll<HTMLButtonElement>("button"),
    ].find((b) => b.textContent?.startsWith("Show 100 more of 250"))!;
    await settled(() => more.click());
    await until(() => text().includes("[199]"));
    const steps = [
      ...view.root.querySelectorAll<HTMLButtonElement>(".debug-steps button"),
    ];
    assert.deepEqual(
      steps.map((b) => b.textContent),
      ["Continue", "Step over", "Step into", "Step out", "Pause", "Stop"],
    );
    await settled(() => steps[5]!.click());
    await until(() => app.debug.store.get().status?.state === "ended");
    assert.ok(
      steps.slice(0, 4).every((b) => b.disabled),
      "the steps stay offered after the end",
    );
  },
);

test(
  "F8 steps over from anywhere while the program is stopped",
  { timeout: 20000 },
  async (t) => {
    const { app } = await setUp(t);
    await app.debug.setLines("main.go", [6]);
    await app.debug.start(app.state.runs[0]!);
    await until(() => app.debug.store.get().status?.state === "stopped");
    const view = await mount(h(App.Provider, { value: app }, h(DebugKeys, {})));
    t.after(() => view.unmount());
    await settled(() =>
      window.dispatchEvent(
        new window.KeyboardEvent("keydown", {
          key: "F8",
          bubbles: true,
          cancelable: true,
        }),
      ),
    );
    await until(() => app.debug.store.get().frames[0]?.line === 7);
  },
);

test(
  "watches are read in the frame shown, kept for the project, and a call is refused",
  { timeout: 20000 },
  async (t) => {
    const { app, p } = await setUp(t);
    await app.debug.setLines("main.go", [4]);
    await app.debug.start(app.state.runs[0]!);
    await until(() => app.debug.store.get().status?.state === "stopped");
    const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
    t.after(() => view.unmount());
    const field = () =>
      view.root.querySelector<HTMLInputElement>(
        'input[aria-label="Add a watch"]',
      )!;
    const watches = () =>
      view.root.querySelector('[aria-label="Watches"]')?.textContent ?? "";
    await until(() => !!field());
    for (const expr of ["n", "items", "call f()"]) {
      await settled(() => {
        field().value = expr;
        field().dispatchEvent(new Event("input", { bubbles: true }));
      });
      await settled(() =>
        field().dispatchEvent(
          new KeyboardEvent("keydown", { key: "Enter", bubbles: true }),
        ),
      );
    }
    await until(
      () =>
        watches().includes("n 4") &&
        watches().includes("[]int len: 250") &&
        watches().includes("cannot call a function"),
    );
    assert.equal(
      app.storage.getItem("flockdeck.watches." + p.id),
      JSON.stringify(["n", "items", "call f()"]),
    );
    await app.debug.step("next");
    await until(() => watches().includes("n 5"));
    const remove = view.root.querySelector<HTMLButtonElement>(
      'button[aria-label="Stop watching call f()"]',
    )!;
    await settled(() => remove.click());
    assert.deepEqual(app.debug.store.get().watches, ["n", "items"]);
  },
);

test("Pause stops a program that is running", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.debug.keepRunning = true;
  await app.debug.start(app.state.runs[0]!);
  await until(() => app.debug.store.get().status?.state === "running");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const pause = [
    ...view.root.querySelectorAll<HTMLButtonElement>(".debug-steps button"),
  ].find((b) => b.textContent === "Pause")!;
  await settled(() => pause.click());
  await until(() => app.debug.store.get().status?.state === "stopped");
  assert.equal(stateText(app.debug.store.get().status), "Paused");
  assert.ok(pause.disabled, "Pause is offered while stopped");
});

test(
  "a breakpoint the debugger cannot place is hollow while the session lasts",
  { timeout: 20000 },
  async (t) => {
    const { app, host } = await setUp(t);
    host.debug.lines = 6;
    await app.debug.setLines("main.go", [3, 9]);
    const { view, editor } = await openFile(t, app);
    const hollow = () =>
      [
        ...view.root.querySelectorAll(
          ".cm-breakpoints .cm-gutterElement.cm-unplaced",
        ),
      ].filter((el) => el.querySelector(".cm-breakpoint")).length;
    await until(() => breakpoints.lines(editor.state).join() === "3,9");
    assert.equal(hollow(), 0, "hollow with no session");
    await app.debug.start(app.state.runs[0]!);
    await until(
      () => app.debug.store.get().unplaced["main.go"]?.join() === "9",
    );
    await until(() => hollow() === 1);
    await app.debug.stop();
    await until(() => hollow() === 0);
  },
);
