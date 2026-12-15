// The debugger in the window: breakpoints in the gutter, a session started
// from a run configuration, the step bar, frames and variables.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTab } from "../src/files/FileTabs.tsx";
import { EditorSettings } from "../src/settings/General.tsx";
import { DebugDock, runningText } from "../src/debug/DebugDock.tsx";
import { DebugKeys } from "../src/debug/keys.tsx";
import { carried, stateText, whyNoDebug } from "../src/debug/debug.ts";
import { actionFor } from "../src/app/shortcuts.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { breakpoints } from "../src/editor/breakpoints.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { clipboard, mount, settled, until, window, isOff } from "./dom.ts";

const main = Array.from({ length: 12 }, (_, i) => `line${i + 1}()`).join("\n");

async function setUp(t: { after(f: () => unknown): void }, role: "owner" | "watch" = "owner") {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/work/orchard", { "main.go": main });
  host.runs.set(p.id, [{ id: "r1", name: "server", command: "go run ./cmd/server" }]);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { app, host, p };
}

/** The lines of main.go the fake host keeps a breakpoint on. */
const kept = (host: FakeHost, projectId: string) => (host.debug.breakpoints.get(projectId)?.["main.go"] ?? []).map((b) => b.line).join();

async function openFile(t: { after(f: () => unknown): void }, app: Controller) {
  const view = await mount(h(App.Provider, { value: app }, h(FileTab, { tab: { kind: "file", path: "main.go", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-editor"));
  return {
    view,
    editor: EditorView.findFromDOM(view.root.querySelector<HTMLElement>(".cm-editor")!)!,
  };
}

test("a breakpoint set in the gutter is kept by the host, and Ctrl+F8 clears it", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  const { view, editor } = await openFile(t, app);
  const dots = () => view.root.querySelectorAll(".cm-breakpoints .cm-gutterElement:not([style*=hidden]) .cm-breakpoint").length;
  assert.ok(view.root.querySelector(".cm-breakpoints"), "no breakpoint gutter");
  // happy-dom lays nothing out, so the gutter's click is sent as the effect it dispatches for line 3.
  await settled(() => editor.dispatch({ effects: breakpoints.toggle.of(3) }));
  await until(() => kept(host, p.id) === "3");
  assert.equal(dots(), 1);
  await settled(() => editor.dispatch({ selection: { anchor: editor.state.doc.line(3).from } }));
  const ctrlF8 = new KeyboardEvent("keydown", {
    code: "F8",
    key: "F8",
    ctrlKey: true,
    bubbles: true,
    cancelable: true,
  });
  Object.defineProperty(ctrlF8, "getModifierState", { value: () => false });
  await settled(() => editor.contentDOM.dispatchEvent(ctrlF8));
  await until(() => kept(host, p.id) === "");
  assert.equal(dots(), 0);
  // Ctrl+Shift+F8 opens the line's breakpoint dialog, as a right-click on the gutter does.
  const ctrlShiftF8 = new KeyboardEvent("keydown", { code: "F8", key: "F8", ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true });
  Object.defineProperty(ctrlShiftF8, "getModifierState", { value: () => false });
  await settled(() => editor.contentDOM.dispatchEvent(ctrlShiftF8));
  assert.deepEqual(app.state.dialog, { kind: "breakpoint", path: "main.go", line: 3 });
});

test("lines added above a breakpoint move it, and the host is told", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  await app.desk.debug.setLines("main.go", [5]);
  const { editor } = await openFile(t, app);
  await until(() => breakpoints.lines(editor.state).join() === "5");
  await settled(() => editor.dispatch({ changes: { from: 0, insert: "a\nb\n" } }));
  await until(() => kept(host, p.id) === "7");
});

test("a watching window has no breakpoints and offers no debugging", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t, "watch");
  const { view } = await openFile(t, app);
  assert.ok(view.root.querySelector(".cm-breakpoints") === null);
  assert.equal(app.desk.debug.store.get().status, undefined);
});

test("debugging stops at a breakpoint, shows the frame's line, steps, and ends", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  await app.desk.debug.setLines("main.go", [3, 9]);
  const run = app.state.runs[0]!;
  assert.equal(whyNoDebug(run), undefined);
  assert.ok(whyNoDebug({ ...run, command: "make build" }));
  const opened: unknown[] = [];
  const realOpen = app.open.bind(app);
  app.open = ((tab: Parameters<Controller["open"]>[0]) => (opened.push(tab), realOpen(tab))) as typeof app.open;
  await app.desk.debug.start(run);
  assert.ok(app.paneShown("debug"));
  assert.ok(
    app.state.dockTerms.some((x) => x.title === "Debug: server"),
    "the program's terminal is in the dock",
  );
  const at = () => app.desk.debug.store.get();
  await until(() => at().status?.state === "stopped");
  assert.equal(at().frames[0]!.line, 3);
  assert.equal(at().frame, at().frames[0]!.id);
  assert.deepEqual(opened.at(-1), {
    kind: "file",
    path: "main.go",
    checkout: "",
    line: 3,
  });

  await app.desk.debug.step("next");
  await until(() => at().status?.state === "stopped" && at().frames[0]?.line === 4);
  await app.desk.debug.step("stepIn");
  await until(() => at().frames[0]?.name === "main.inner");
  await app.desk.debug.step("stepOut");
  await until(() => at().frames[0]?.name === "main.main" && at().frames[0]?.line === 5);
  await app.desk.debug.step("continue");
  await until(() => at().frames[0]?.line === 9);
  await app.desk.debug.step("continue");
  await until(() => at().status?.state === "ended");
  assert.equal(stateText(at().status), "Ended with exit code 0");
  assert.equal(host.debug.sessions.get(p.id)?.state.state, "ended");
});

test("the Debug view lists frames and opens variables one level, and an array a page, at a time", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  await app.desk.debug.setLines("main.go", [2]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("items"));
  assert.match(text(), /Stopped at a breakpoint, main\.go line 2/);
  assert.equal(view.root.querySelectorAll("[aria-label=Frames] li").length, 2);
  assert.match(text(), /proc\.go:250/, "a frame outside the checkout names its file");
  const row = (name: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".debug-var")].find((b) => b.textContent?.includes(name))!;
  assert.ok(!text().includes("[0]"), "an array was read before it was opened");
  // From the keyboard: the variables are one Tab stop, Right opens one, and Left goes back to its scope.
  const key = (el: Element, k: string) => settled(() => el.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));
  assert.equal(view.root.querySelectorAll("[aria-label=Variables] [tabindex='0']").length, 1);
  row("items").focus();
  await key(row("items"), "ArrowRight");
  await until(() => text().includes("[99]"));
  assert.equal(row("items").getAttribute("aria-expanded"), "true");
  await key(row("[0]"), "ArrowLeft");
  assert.ok(document.activeElement === row("items"), "Left did not go to the item above");
  assert.equal(view.root.querySelectorAll("[aria-label=Frames] [tabindex='0']").length, 1, "the frames are one Tab stop");
  assert.ok(!text().includes("[100]"));
  const more = [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent?.startsWith("Show 100 more of 250"))!;
  await settled(() => more.click());
  await until(() => text().includes("[199]"));
  const steps = [...view.root.querySelectorAll<HTMLButtonElement>(".debug-steps button")];
  assert.deepEqual(
    steps.map((b) => b.textContent),
    ["Continue", "Step over", "Step into", "Step out", "Run to cursor", "Pause", "Stop"],
  );
  await settled(() => steps[6]!.click());
  await until(() => app.desk.debug.store.get().status?.state === "ended");
  assert.ok(
    steps.slice(0, 5).every(isOff),
    "the steps stay offered after the end",
  );
});

test("a variable of the stopped program is set from its pencil or F2, and a call is refused", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  await app.desk.debug.setLines("main.go", [2]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, [h(DebugDock, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("items"));
  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]');
  const answer = async (value: string) => {
    const input = dialog()!.querySelector<HTMLInputElement>("input")!;
    input.value = value;
    await settled(() => input.dispatchEvent(new Event("input", { bubbles: true })));
    await settled(() => [...dialog()!.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Set")!.click());
  };
  // A scope is not set; a variable in it is.
  assert.ok(view.root.querySelector('[aria-label="Set Locals"]') === null);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Set n"]')!.click());
  assert.match(dialog()!.textContent!, /Set n/);
  await answer("call f()");
  assert.match(dialog()!.textContent!, /cannot call a function/);
  await answer("42");
  await until(() => !dialog());
  assert.deepEqual(host.debug.set, [{ ref: 1001, name: "n", value: "42" }]);
  const n = [...view.root.querySelectorAll<HTMLButtonElement>(".debug-var")].find((b) => b.textContent?.startsWith("▸") === false && b.textContent.includes("n 42"))!;
  assert.ok(n, "n does not show its new value");
  await settled(() => n.dispatchEvent(new KeyboardEvent("keydown", { key: "F2", bubbles: true, cancelable: true })));
  assert.match(dialog()!.textContent!, /Set n/);
});

test("F8 steps over from anywhere while the program is stopped", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  await app.desk.debug.setLines("main.go", [6]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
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
  await until(() => app.desk.debug.store.get().frames[0]?.line === 7);

  // A terminal's program has F8 to itself.
  const term = document.createElement("div");
  term.className = "term";
  const inner = document.createElement("textarea");
  term.append(inner);
  view.root.append(term);
  const press = new KeyboardEvent("keydown", { key: "F8", bubbles: true, cancelable: true });
  inner.dispatchEvent(press);
  await settled();
  assert.equal(press.defaultPrevented, false);
  assert.equal(app.desk.debug.store.get().frames[0]?.line, 7);
});

test("watches are read in the frame shown, kept for the project, and a call is refused", { timeout: 20000 }, async (t) => {
  const { app, p } = await setUp(t);
  await app.desk.debug.setLines("main.go", [4]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const field = () => view.root.querySelector<HTMLInputElement>('input[aria-label="Add a watch"]')!;
  const watches = () => view.root.querySelector('[aria-label="Watches"]')?.textContent ?? "";
  await until(() => !!field());
  for (const expr of ["n", "items", "call f()"]) {
    await settled(() => {
      field().value = expr;
      field().dispatchEvent(new Event("input", { bubbles: true }));
    });
    await settled(() => field().dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  }
  await until(() => watches().includes("n 4") && watches().includes("[]int len: 250") && watches().includes("cannot call a function"));
  assert.equal(app.storage.getItem("flockdeck.watches." + p.id), JSON.stringify(["n", "items", "call f()"]));
  await app.desk.debug.step("next");
  await until(() => watches().includes("n 5"));
  // n changed since the last stop and is marked; items did not.
  await until(() => view.root.querySelector("[aria-label=Watches] .is-changed")?.textContent === " 5");
  assert.equal(view.root.querySelectorAll("[aria-label=Watches] .is-changed").length, 1);
  assert.match(watches(), /n 5 \(changed since the last stop\)/);
  const remove = view.root.querySelector<HTMLButtonElement>('button[aria-label="Stop watching call f()"]')!;
  await settled(() => remove.click());
  assert.deepEqual(app.desk.debug.store.get().watches, ["n", "items"]);
  // Delete on a watch stops watching it, from the keyboard.
  const watch = [...view.root.querySelectorAll<HTMLButtonElement>("[aria-label=Watches] .debug-var")].find((b) => b.textContent?.startsWith("n"))!;
  watch.focus();
  await settled(() => watch.dispatchEvent(new KeyboardEvent("keydown", { key: "Delete", bubbles: true, cancelable: true })));
  assert.deepEqual(app.desk.debug.store.get().watches, ["items"]);
  // The focus goes to the watch left, not to the page.
  const left = () => view.root.querySelector("[aria-label=Watches] .debug-var");
  await until(() => !!left() && document.activeElement === left()).catch(() => assert.fail(`the focus is on ${document.activeElement?.tagName}`));
});

test("Pause stops a program that is running", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.debug.keepRunning = true;
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "running");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const pause = [...view.root.querySelectorAll<HTMLButtonElement>(".debug-steps button")].find((b) => b.textContent === "Pause")!;
  await settled(() => pause.click());
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  assert.equal(stateText(app.desk.debug.store.get().status), "Paused");
  assert.ok(isOff(pause), "Pause is offered while stopped");
});

test("while the program runs, the dock says where it will stop, and how to set a breakpoint when it has none", () => {
  assert.equal(runningText(0, "Ctrl+F8"), "The program is running. No breakpoints are set. Click beside a line number, or press Ctrl+F8 on a line, to set one. Until then it stops only when paused.");
  assert.equal(runningText(1, "Ctrl+F8"), "The program is running. It stops at its breakpoint.");
  assert.equal(runningText(3, "Ctrl+F8"), "The program is running. It stops at one of its 3 breakpoints.");
});

test("before a stop the Debug view lists the breakpoints, each opening its line and removed with Delete, and takes watches for the next stop", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  await app.desk.debug.setLines("main.go", [2, 4]);
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll<HTMLButtonElement>('[aria-label="Breakpoints"] .debug-frame')];
  await until(() => rows().length === 2);
  assert.match(view.root.querySelector('[aria-label="Breakpoints"] h3')!.textContent!, /Breakpoints \(2\)/);
  assert.deepEqual(rows().map((r) => r.textContent), ["main.go:2", "main.go:4"]);
  await settled(() => rows()[1]!.click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "file" && x.path === "main.go" && x.line === 4)), "its line opens");
  rows()[0]!.focus();
  await settled(() => rows()[0]!.dispatchEvent(new KeyboardEvent("keydown", { key: "Delete", bubbles: true, cancelable: true })));
  await until(() => kept(host, p.id) === "4");
  // The focus goes to the breakpoint left, not to the page.
  await until(() => rows().length === 1 && document.activeElement === rows()[0]).catch(() => assert.fail(`the focus is on ${document.activeElement?.tagName}`));

  const field = view.root.querySelector<HTMLInputElement>('input[aria-label="Add a watch"]')!;
  await settled(() => {
    field.value = "n";
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  assert.match(view.root.querySelector('[aria-label="Watches"]')!.textContent!, /n Read when the program stops/);
  assert.deepEqual(app.desk.debug.store.get().watches, ["n"]);
});

test("a breakpoint the debugger cannot place is hollow while the session lasts", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.debug.lines = 6;
  await app.desk.debug.setLines("main.go", [3, 9]);
  const { view, editor } = await openFile(t, app);
  const dots = () => [...view.root.querySelectorAll<HTMLElement>(".cm-breakpoints .cm-gutterElement:not([style*=hidden]) .cm-breakpoint.cm-bp-off")];
  const hollow = () => dots().length;
  await until(() => breakpoints.lines(editor.state).join() === "3,9");
  assert.equal(hollow(), 0, "hollow with no session");
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().unplaced["main.go"]?.map((u) => u.line).join() === "9");
  await until(() => hollow() === 1);
  assert.equal(dots()[0]!.title, "Breakpoint. Not set: no code at this line");
  await app.desk.debug.stop();
  await until(() => hollow() === 0);
});

test("an edit moves each breakpoint with its condition, and setting or clearing one leaves the others' alone", () => {
  const was = [{ line: 3, condition: "i > 2" }, { line: 8, log: "at {i}" }];
  assert.deepEqual(carried(was, [5, 10]), [{ line: 5, condition: "i > 2" }, { line: 10, log: "at {i}" }]);
  assert.deepEqual(carried(was, [3, 6, 8]), [{ line: 3, condition: "i > 2" }, { line: 6 }, { line: 8, log: "at {i}" }]);
  assert.deepEqual(carried(was, [8]), [{ line: 8, log: "at {i}" }]);
});

test("a right-click in the gutter edits the line's breakpoint: a condition and hit count, refused calls, and a logpoint", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  const { view, editor } = await openFile(t, app);
  const dialogs = await mount(h(App.Provider, { value: app }, h(Dialogs, {})));
  t.after(() => dialogs.unmount());
  // happy-dom lays nothing out, so every gutter row is at the top: a right-click there is on line 1.
  const row = view.root.querySelector<HTMLElement>(".cm-breakpoints .cm-gutterElement:not([style*=hidden])") ?? view.root.querySelector<HTMLElement>(".cm-breakpoints")!;
  await settled(() => row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  assert.deepEqual(app.state.dialog, { kind: "breakpoint", path: "main.go", line: 1 });
  const field = (start: string) => [...dialogs.root.querySelectorAll<HTMLInputElement>("input")].find((i) => dialogs.root.querySelector(`label[for="${i.id}"]`)?.textContent?.startsWith(start))!;
  // The dialog's code loads the first time it opens.
  await until(() => !!field("Condition"));
  const type = (start: string, text: string) =>
    settled(() => {
      field(start).value = text;
      field(start).dispatchEvent(new Event("input", { bubbles: true }));
    });
  const press = (text: string) => settled(() => [...dialogs.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text)!.click());
  await type("Condition", "call f()");
  await press("Set breakpoint");
  await until(() => dialogs.root.textContent!.includes("cannot call a function"));
  assert.equal(kept(host, p.id), "", "a refused breakpoint stays");
  await type("Condition", "false");
  await type("Hit count", ">= 2");
  await press("Set breakpoint");
  await until(() => !app.state.dialog);
  assert.deepEqual(host.debug.breakpoints.get(p.id)?.["main.go"], [{ line: 1, condition: "false", hits: ">= 2" }]);
  const dot = () => view.root.querySelector<HTMLElement>(".cm-breakpoints .cm-gutterElement:not([style*=hidden]) .cm-breakpoint");
  await until(() => !!dot()?.classList.contains("cm-bp-if"));
  assert.equal(dot()!.title, "Breakpoint, if false, on hit >= 2");

  await settled(() => app.store.set({ dialog: { kind: "breakpoint", path: "main.go", line: 1 } }));
  assert.equal(field("Condition").value, "false", "the dialog shows what the breakpoint has");
  await type("Condition", "");
  await type("Hit count", "");
  await type("Log message", "n is {n}");
  await press("Set logpoint");
  await until(() => dot()?.textContent === "◆");
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "ended");
  const term = [...host.terminals.values()].find((x) => x.title === "Debug: server")!;
  assert.match(term.output, /n is 3\r\n/);
  void editor;
});

test("a condition the debugger cannot read leaves a hollow dot that says why", { timeout: 20000 }, async (t) => {
  const { app, host } = await setUp(t);
  host.debug.keepRunning = true;
  await app.desk.debug.setBreakpoint("main.go", { line: 4, condition: "x ==" });
  const { view } = await openFile(t, app);
  await app.desk.debug.start(app.state.runs[0]!);
  const dot = () => view.root.querySelector<HTMLElement>(".cm-breakpoints .cm-gutterElement:not([style*=hidden]) .cm-breakpoint.cm-bp-off");
  await until(() => !!dot());
  assert.equal(dot()!.title, "Breakpoint, if x ==. Not set: could not parse the condition");
});

test("Alt+F9 runs to the caret's line, and the thread picker shows another goroutine's frames", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  assert.deepEqual(actionFor({ code: "F9", key: "F9", altKey: true, ctrlKey: false, metaKey: false, shiftKey: false }, "editor", false), { type: "runToCursor" });
  assert.deepEqual(actionFor({ code: "F8", key: "F8", altKey: true, ctrlKey: false, metaKey: false, shiftKey: false }, "editor", false), { type: "evaluate" });
  await app.desk.debug.setLines("main.go", [2]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  app.open({ kind: "file", path: "main.go", checkout: "", line: 7 });
  await app.desk.debug.runToCursor();
  await until(() => app.desk.debug.store.get().frames[0]?.line === 7);
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const picker = () => view.root.querySelector<HTMLSelectElement>(".debug-thread select");
  await until(() => !!picker());
  assert.deepEqual([...picker()!.options].map((o) => o.textContent), ["main", "worker"]);
  await settled(() => {
    picker()!.value = "2";
    picker()!.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await until(() => app.desk.debug.store.get().frames[0]?.name === "main.worker");
  assert.equal(app.desk.debug.store.get().thread, 2);
});

test("Evaluate reads an expression in the frame shown, and Alt+F8 fills it", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  await app.desk.debug.setLines("main.go", [4]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const box = () => view.root.querySelector<HTMLInputElement>('input[aria-label="Evaluate"]');
  await until(() => !!box());
  await settled(() => app.desk.debug.askEvaluate(" items "));
  assert.equal(box()!.value, "items");
  assert.ok(document.activeElement === box());
  await settled(() => box()!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  const result = () => view.root.querySelector('[aria-label="Result"]')?.textContent ?? "";
  await until(() => result().includes("[]int len: 250"));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".debug-evaluate button")].find((b) => b.textContent === "Watch")!.click());
  assert.deepEqual(app.desk.debug.store.get().watches, ["items"]);
  await settled(() => app.desk.debug.askEvaluate("call f()"));
  await settled(() => box()!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  await until(() => result().includes("cannot call a function"));
});

test("a Node.js program and test are debugged once the host has js-debug, whose path Settings keeps", { timeout: 20000 }, async (t) => {
  const { app, host, p } = await setUp(t);
  host.runs.set(p.id, [
    { id: "r1", name: "server", command: "go run ./cmd/server" },
    { id: "r2", name: "api", command: "npm run dev" },
    { id: "r3", name: "unit", command: "node --test" },
  ]);
  await app.desk.runs.load(p.id);
  const at = () => app.desk.debug.store.get();
  await until(() => at().adapters?.jsDebug === "js-debug-adapter");
  const node = app.state.runs.find((r) => r.id === "r2")!;
  assert.equal(whyNoDebug(node, at().adapters), undefined);
  await app.desk.debug.start(node);
  assert.ok(app.state.dockTerms.some((x) => x.title === "Debug: api"));
  await until(() => at().status?.state === "ended");

  await app.desk.debug.startJSTest(app.state.runs.find((r) => r.id === "r3")!, "src/sum.test.ts", ["sums", "adds one"]);
  assert.deepEqual(host.debug.testedJS, [{ id: "r3", file: "src/sum.test.ts", name: ["sums", "adds one"] }]);

  // Without js-debug, Debug says how to install it, here and in Settings.
  host.debug.jsDebug = undefined;
  const view = await mount(h(App.Provider, { value: app }, h(EditorSettings, null)));
  t.after(() => view.unmount());
  const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "js-debug path")!;
  const input = view.root.querySelector<HTMLInputElement>(`[id="${label.getAttribute("for")}"]`)!;
  input.value = "/opt/js-debug/src/dapDebugServer.js";
  input.dispatchEvent(new Event("input", { bubbles: true }));
  await settled();
  const save = [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Save path")!;
  await settled(() => save.click());
  await until(() => host.settings.debug.jsDebug === "/opt/js-debug/src/dapDebugServer.js");
  await until(() => at().adapters?.noJSDebug !== undefined);
  const why = "To debug Node.js programs, install js-debug and give the path to its dapDebugServer.js in Settings > Editor, under Debugging.";
  assert.equal(whyNoDebug(node, at().adapters), why);
  await until(() => view.root.textContent!.includes(why));
});

test("the keyboard shortcuts list has the debugger's keys and F6", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  app.store.set({ dialog: { kind: "help" } });
  const view = await mount(h(App.Provider, { value: app }, h(Dialogs, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("F6 / Shift+F6"));
  const text = view.root.textContent!;
  for (const s of ["F9Continue, while the debugger is paused", "Shift+F8Step out, while the debugger is paused", "F6 / Shift+F6Next or previous part of the window"]) assert.ok(text.includes(s), s);
});

test("with nothing debugged yet, the Debug view opens Run configurations", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  const open = () => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Run configurations");
  await until(() => !!open());
  await settled(() => open()!.click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "runs")));
});

test("a frame, or the whole stack, is copied from a frame's menu, to paste where it is needed", { timeout: 20000 }, async (t) => {
  const { app } = await setUp(t);
  const written = clipboard(t, async () => "");
  await app.desk.debug.setLines("main.go", [2]);
  await app.desk.debug.start(app.state.runs[0]!);
  await until(() => app.desk.debug.store.get().status?.state === "stopped");
  const view = await mount(h(App.Provider, { value: app }, h(DebugDock, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll("[aria-label=Frames] li").length === 2);
  const frames = app.desk.debug.store.get().frames;
  const item = async (label: string) => {
    await settled(() => view.root.querySelector("[aria-label=Frames] li")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
    await settled(() => [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith(label))!.click());
  };
  await item("Copy frame");
  await item("Copy stack");
  await until(() => written.length === 2);
  assert.match(written[0]!, new RegExp(`^${frames[0]!.name} .*main\\.go:2$`));
  assert.equal(written[1]!.split("\n").length, 2);
  assert.match(written[1]!.split("\n")[1]!, /proc\.go:250$/);
});
