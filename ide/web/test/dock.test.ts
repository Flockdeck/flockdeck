// Panes that move: the layout model, the controller's moves and what it
// keeps, the Options menu, the moves in Search, and a pane that keeps its
// state where it lands.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { find, tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { terminal } from "../src/term/terminals.ts";
import { shellTitles } from "../src/term/shells.ts";
import { DockArea, DropTargets, PaneLayer } from "../src/dock/Panes.tsx";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { CommandBox } from "../src/search/CommandBox.tsx";
import {
  defaultPanes,
  dropBox,
  dropPlace,
  fitRect,
  hide,
  homes,
  isShown,
  moveTo,
  occupant,
  parsePanes,
  serialPanes,
  setRatio,
  show,
  stripeSpot,
  toggle,
} from "../src/dock/model.ts";
import { Stripe } from "../src/app/ToolWindow.tsx";
import { readFileSync } from "node:fs";
import { button, mount, settled, until, window } from "./dom.ts";
import { panesOf } from "../src/desk/panes.ts";

test("a pane shows in its half of an area in place of the one there, and two halves split the area", () => {
  let ps = show(defaultPanes(), "files");
  ps = show(ps, "sessions");
  assert.deepEqual(ps.shown, ["sessions"], "Sessions takes Files' place: both live at the left top");
  ps = moveTo(ps, "files", { at: "left", half: 1 });
  assert.equal(occupant(ps, "left", 0), "sessions");
  assert.equal(occupant(ps, "left", 1), "files", "split: one above the other");
  ps = show(ps, "terminal");
  assert.deepEqual(ps.shown, ["sessions", "files", "terminal"]);
  assert.equal(toggle(ps, "terminal").shown.includes("terminal"), false);
  assert.ok(hide(ps, "debug") === ps, "hiding what is hidden changes nothing");
});

test("a move shows the pane where it lands, and into the editor it leaves the docks", () => {
  let ps = show(defaultPanes(), "files");
  ps = moveTo(ps, "terminal", { at: "right", half: 0 });
  assert.deepEqual(ps.place.terminal, { at: "right", half: 0 });
  assert.ok(isShown(ps, "terminal"));
  ps = moveTo(ps, "files", { at: "editor" });
  assert.equal(isShown(ps, "files"), false);
  assert.deepEqual(ps.place.files, { at: "editor" });
  // A floating pane displaces nothing.
  ps = moveTo(ps, "debug", { at: "float" });
  ps = moveTo(ps, "tests", { at: "float" });
  assert.ok(isShown(ps, "debug") && isShown(ps, "tests"));
});

test("a saved layout reads back as it was, and what it cannot read is left at its default", () => {
  let ps = moveTo(show(defaultPanes(), "files"), "terminal", { at: "left", half: 1 });
  ps = setRatio({ ...ps, size: { left: 300 }, float: { debug: { x: 10, y: 20, w: 400, h: 300 } } }, "left", 0.3);
  assert.deepEqual(parsePanes(serialPanes(ps)), ps);
  assert.deepEqual(parsePanes(null), defaultPanes());
  assert.deepEqual(parsePanes("{nope"), defaultPanes());
  const odd = parsePanes(JSON.stringify({ place: { files: { at: "top" }, nope: { at: "editor" } }, shown: ["files", "sessions", "gone"], ratio: { left: 7 }, size: { right: -4 } }));
  assert.deepEqual(odd.place, homes);
  assert.deepEqual(odd.shown, ["sessions"], "one pane to each half, and only panes that exist");
  assert.equal(odd.ratio.left, 0.85);
  assert.equal(odd.size.right, undefined);
});

test("a drag over the work area lands at a side's top or bottom, the bottom's left or right, or the editor", () => {
  const work = { left: 0, top: 0, right: 1000, bottom: 800 };
  assert.deepEqual(dropPlace(20, 100, work), { at: "left", half: 0 });
  assert.deepEqual(dropPlace(20, 700, work), { at: "left", half: 1 });
  assert.deepEqual(dropPlace(990, 100, work), { at: "right", half: 0 });
  assert.deepEqual(dropPlace(300, 780, work), { at: "bottom", half: 0 });
  assert.deepEqual(dropPlace(700, 780, work), { at: "bottom", half: 1 });
  assert.deepEqual(dropPlace(500, 300, work), { at: "editor" });
  assert.equal(dropPlace(500, 900, work), undefined, "outside the work area it goes nowhere");
  assert.deepEqual(dropBox({ at: "left", half: 1 }, work), { left: 0, top: 400, right: 200, bottom: 800 });
  // A float saved on a larger screen is brought back into the window.
  assert.deepEqual(fitRect({ x: 1800, y: 900, w: 500, h: 400 }, { w: 1200, h: 800 }), { x: 700, y: 400, w: 500, h: 400 });
});

async function desk(t: { after(f: () => unknown): void }, storage = memoryStorage()) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { host, app, storage };
}

test("the controller moves panes in and out of the editor as tabs, and keeps the layout on this device", { timeout: 20000 }, async (t) => {
  const { app, storage } = await desk(t);
  assert.ok(app.paneShown("files"), "Files shows on a wide window, as before");
  app.movePane("structure", { at: "editor" });
  assert.ok(find(app.state.layout, tabId({ kind: "pane", pane: "structure" })), "a pane in the editor is a tab");
  assert.ok(app.paneShown("structure"));
  app.movePane("structure", { at: "right", half: 0 });
  assert.equal(find(app.state.layout, tabId({ kind: "pane", pane: "structure" })), undefined, "its tab closes as it leaves");
  // Settings, a tab before, opens where it was moved to.
  app.movePane("settings", { at: "bottom", half: 1 });
  app.hidePane("settings");
  app.openSettings();
  assert.ok(isShown(panesOf(app.state), "settings"));
  assert.equal(find(app.state.layout, "settings"), undefined);

  const again = deskController(createClient(new FakeHost().connect), storage);
  t.after(() => again.dispose());
  assert.deepEqual(again.state.panes, panesOf(app.state), "a new window on this device has the same layout");

  app.movePane("files", { at: "editor" });
  app.resetLayout();
  assert.deepEqual(panesOf(app.state).place, homes);
  assert.deepEqual(panesOf(app.state).shown, ["files"]);
  assert.equal(find(app.state.layout, tabId({ kind: "pane", pane: "files" })), undefined, "Reset layout closes the tabs of moved panes");

  // A layout made with care comes back with Undo, a pane moved into the editor as its tab again.
  const toast = app.state.toast!;
  assert.equal(toast.text, "The panes are back where they started");
  toast.action!.run();
  assert.equal(panesOf(app.state).place.files.at, "editor");
  assert.ok(isShown(panesOf(app.state), "settings"));
  assert.ok(find(app.state.layout, tabId({ kind: "pane", pane: "files" })), "Files is a tab of the editor again");
  assert.deepEqual(JSON.parse(storage.getItem("flockdeck.panes")!).place.files, { at: "editor" }, "and kept on this device");
});

test("before panes could move, the sizes and an open terminal were kept; they carry over", () => {
  const storage = memoryStorage();
  storage.setItem("flockdeck.sizes", JSON.stringify({ toolWidth: 300, dockHeight: 240, dockOpen: true }));
  const app = deskController(createClient(new FakeHost().connect), storage);
  assert.deepEqual(panesOf(app.state).size, { left: 300, bottom: 240 });
  assert.deepEqual(panesOf(app.state).shown, ["files", "terminal"]);
  app.dispose();
});

function areas(app: Controller) {
  return h(App.Provider, { value: app }, [h(DockArea, { area: "left" }), h(EditorArea, {}), h(DockArea, { area: "right" }), h(DockArea, { area: "bottom" }), h(PaneLayer, {})]);
}

test("a pane's Options menu moves it, keeps the same element, and puts the focus in it", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[data-pane="files"] .tree-row'));
  const drawn = view.root.querySelector('[data-pane="files"] .pane-host')!;
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Options for Files"]')!.click());
  const item = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith("Move to Right bottom"))!;
  assert.ok(item, "the menu lists the places");
  assert.ok([...view.root.querySelectorAll("[role=menuitem]")].some((m) => m.textContent?.startsWith("Move to Left top") && (m as HTMLButtonElement).disabled), "where it is now is not offered");
  await settled(() => item.click());
  const right = view.root.querySelector(".dock-area-right")!;
  assert.ok(right.querySelector('[data-pane="files"]'), "Files is at the right");
  assert.ok(view.root.querySelector(".dock-area-left") === null, "and the left, empty, is gone");
  assert.ok(right.querySelector(".pane-host") === drawn, "the same element: nothing was drawn again");
  await until(() => !!document.activeElement?.closest('[data-pane="files"]'));

  // Into the editor, as a tab, still the same element.
  app.movePane("files", { at: "editor" });
  await settled();
  assert.ok(view.root.querySelector('main.groups [data-pane="files"] .pane-host') === drawn);
});

test("Search has a command for each move, and Reset layout", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  app.store.set({ command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, [h(CommandBox, {}), h(DockArea, { area: "bottom" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "move terminal to bottom right";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => !!view.root.querySelector(".command-row"));
  assert.match(view.root.querySelector(".command-row")!.textContent!, /Move Terminal to Bottom right/);
  await settled(() => input.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true }) as unknown as Event));
  assert.deepEqual(panesOf(app.state).place.terminal, { at: "bottom", half: 1 });
  assert.ok(isShown(panesOf(app.state), "terminal"));
  assert.ok((await actionRows(app, "reset layout")).some((r) => r.endsWith("Reset layout")));
});

test("Search opens every tool window that has a key, and Go to symbol", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  for (const name of ["Worktrees", "Team", "Structure", "Go to symbol"]) assert.ok((await actionRows(app, name)).some((r) => r.includes(name)), name);
});

/** The rows Search lists among its actions for query. */
async function actionRows(app: Controller, query: string): Promise<string[]> {
  app.store.set({ command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = query;
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => !!view.root.querySelector(".command-row"));
  const rows = [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  view.unmount();
  return rows;
}

test("a terminal moved to another area keeps its screen: it is not attached or drawn again", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  const id = (await app.openShell())!;
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const held = terminal(app, id, "shell");
  await new Promise<void>((r) => held.onReady(r));
  host.output(id, "kept\r\n");
  const lines = () => {
    const b = held.term.buffer.active;
    return Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).join("\n");
  };
  await until(() => lines().includes("kept"));
  const screen = view.root.querySelector('[data-pane="terminal"] .term-box')!;
  const attaches = host.calls.filter((c) => c.method === "term.attach").length;

  await settled(() => app.movePane("terminal", { at: "left", half: 1 }));
  assert.ok(view.root.querySelector(".dock-area-left .term-box") === screen, "the same screen, at the left");
  await settled(() => app.movePane("terminal", { at: "float" }));
  await settled(() => app.movePane("terminal", { at: "editor" }));
  assert.ok(view.root.querySelector("main.groups .term-box") === screen, "and in the editor");
  assert.equal(host.calls.filter((c) => c.method === "term.attach").length, attaches, "not attached again");
  assert.ok(lines().includes("kept"));
});

test("a terminal scrolled up from its newest output offers Latest, which goes back to it", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const id = (await app.openShell())!;
  app.showPane("terminal");
  // xterm scrolls by its viewport, which needs a layout this DOM does not have: the scroll is stood in for.
  const held = terminal(app, id, "shell");
  const at = { viewportY: 30, baseY: 40 };
  let scrolled = () => {};
  Object.defineProperty(held.term, "buffer", { configurable: true, value: { active: at } });
  Object.defineProperty(held.term, "onScroll", { configurable: true, value: (l: () => void) => ((scrolled = l), { dispose() {} }) });
  held.term.scrollToBottom = () => {
    at.viewportY = at.baseY;
    scrolled();
  };
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const latest = () => [...view.root.querySelectorAll('[data-pane="terminal"] button')].find((x) => x.textContent === "Latest") as HTMLButtonElement | undefined;
  await until(() => !!latest());
  await settled(() => latest()!.click());
  assert.equal(at.viewportY, at.baseY);
  await until(() => !latest());
});

test("Find in terminal from a terminal's menu searches that terminal, not the one in front", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const first = (await app.openShell())!;
  await app.openShell();
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const held = terminal(app, first, "shell");
  const asked: string[] = [];
  held.find = (q) => void asked.push(q);
  app.store.set({ command: { chip: "Everything", find: true, term: first } });
  const box = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => box.unmount());
  const field = box.root.querySelector<HTMLInputElement>("#find-term")!;
  await settled(() => {
    field.value = "kept";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.deepEqual(asked, ["kept"]);
});

test("a shell renamed from its tab's menu keeps the name in its tab, in every window", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  const id = (await app.openShell())!;
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".dock [role=tab]").length === 1);
  await settled(() => view.root.querySelector(".dock .tab")!.dispatchEvent(new window.MouseEvent("contextmenu", { bubbles: true, cancelable: true }) as unknown as Event));
  const item = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith("Rename shell"))!;
  await settled(() => item.click());
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "rename" && dialog.value === "shell");
  await assert.rejects(dialog.run("a\nb"), /one line/);
  await settled(() => dialog.run("server"));
  await until(() => view.root.querySelector(".dock [role=tab]")!.textContent === "server");

  // Another window has the new name told to it.
  const other = deskController(createClient(host.connect), memoryStorage());
  t.after(() => other.dispose());
  await until(() => other.state.conn.status === "connected");
  await settled(() => other.switchProject(app.state.projectId!));
  await until(() => other.state.dockTerms.some((x) => x.id === id));
  await settled(() => (app.askRenameShell(id), (app.state.dialog as { run(n: string): Promise<void> }).run("api")));
  await until(() => other.state.dockTerms.find((x) => x.id === id)?.title === "api");
});

test("shells of one name are told apart in their tabs, and Close other shells keeps the one asked for", { timeout: 20000 }, async (t) => {
  assert.deepEqual([...shellTitles([{ id: "a", title: "bash" }, { id: "b", title: "Tests" }, { id: "c", title: "bash" }]).values()], ["bash", "Tests", "bash (2)"]);
  const { app } = await desk(t);
  for (let i = 0; i < 3; i++) await app.openShell();
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const tabs = () => [...view.root.querySelectorAll(".dock [role=tab]")];
  await until(() => tabs().length === 3);
  assert.deepEqual(tabs().map((x) => x.textContent), ["shell", "shell (2)", "shell (3)"]);
  const middle = app.state.dockTerms[1]!.id;
  await settled(() => tabs()[1]!.parentElement!.dispatchEvent(new window.MouseEvent("contextmenu", { bubbles: true, cancelable: true }) as unknown as Event));
  const item = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith("Close other shells"))!;
  await settled(() => item.click());
  await until(() => app.state.dockTerms.length === 1);
  assert.equal(app.state.dockTerms[0]!.id, middle);
  assert.equal(app.state.dockActive, middle);
});

test("dragging a pane's head shows where it would land, drops it there, and Esc cancels", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, [h("div", { class: "work" }, [h(DockArea, { area: "left" }), h(DockArea, { area: "right" })]), h(PaneLayer, {}), h(DropTargets, {})]));
  t.after(() => view.unmount());
  const work = view.root.querySelector<HTMLElement>(".work")!;
  work.getBoundingClientRect = () => ({ left: 0, top: 0, right: 1000, bottom: 800, x: 0, y: 0, width: 1000, height: 800, toJSON: () => ({}) }) as DOMRect;
  await until(() => !!view.root.querySelector('[data-pane="files"] .tool-head h2'));
  const pointer = (type: string, x: number, y: number, at: EventTarget = globalThis) =>
    settled(() => at.dispatchEvent(new window.PointerEvent(type, { clientX: x, clientY: y, button: 0, bubbles: true }) as unknown as Event));
  const head = () => view.root.querySelector('[data-pane="files"] .tool-head h2')!;

  await pointer("pointerdown", 100, 100, head());
  await pointer("pointermove", 990, 700);
  assert.equal(view.root.querySelector(".drop-target")?.textContent, "Right bottom");
  await settled(() => globalThis.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Escape" }) as unknown as Event));
  assert.ok(view.root.querySelector(".drop-target") === null);
  await pointer("pointerup", 990, 700);
  assert.deepEqual(panesOf(app.state).place.files, homes.files, "Esc left it where it was");

  await pointer("pointerdown", 100, 100, head());
  await pointer("pointermove", 990, 100);
  await pointer("pointerup", 990, 100);
  assert.deepEqual(panesOf(app.state).place.files, { at: "right", half: 0 });
  assert.ok(view.root.querySelector('.dock-area-right [data-pane="files"]'));
});

test("a pane's stripe button is on the side the pane is on: a side's at the top, the bottom's at the foot", () => {
  assert.deepEqual(stripeSpot({ at: "left", half: 1 }, "bottom"), { side: "left", group: "top" });
  assert.deepEqual(stripeSpot({ at: "right", half: 0 }, "bottom"), { side: "right", group: "top" });
  assert.deepEqual(stripeSpot({ at: "bottom", half: 0 }, "top"), { side: "left", group: "bottom" });
  assert.deepEqual(stripeSpot({ at: "bottom", half: 1 }, "top"), { side: "right", group: "bottom" });
  assert.deepEqual(stripeSpot({ at: "editor" }, "top"), { side: "left", group: "top" }, "in the editor, where it always was");
  assert.deepEqual(stripeSpot({ at: "float" }, "bottom"), { side: "left", group: "bottom" });
});

test("moving a pane to the right moves its stripe button to a stripe at the right", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, [h(Stripe, { side: "left" }), h(Stripe, { side: "right" })]));
  t.after(() => view.unmount());
  const stripeOf = (name: string) => view.root.querySelector(`.stripe[aria-label^="${name}"]`)?.closest(".stripe-bar");
  assert.ok(view.root.querySelector(".stripe-right") === null, "no right stripe while nothing is there");
  assert.ok(stripeOf("Structure")?.classList.contains("stripe-left"));
  await settled(() => app.movePane("structure", { at: "right", half: 0 }));
  assert.ok(stripeOf("Structure")?.classList.contains("stripe-right"));
  await settled(() => app.movePane("terminal", { at: "bottom", half: 1 }));
  const right = [...view.root.querySelectorAll(".stripe-right .stripe")].map((b) => b.getAttribute("aria-label")!.split(" (")[0]);
  assert.deepEqual(right, ["Structure", "Terminal"], "the bottom's right half has its buttons at the foot of the right stripe");
  await settled(() => view.root.querySelector<HTMLButtonElement>('.stripe-right [aria-label^="Structure"]')!.click());
  assert.ok(!isShown(panesOf(app.state), "structure"), "the button still hides its pane");
  await settled(() => view.root.querySelector<HTMLButtonElement>('.stripe-right [aria-label^="Structure"]')!.click());
  assert.ok(isShown(panesOf(app.state), "structure"), "and shows it");
});

test("Search docked as a pane stays open on a choice and keeps its query; the popup still closes", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  app.movePane("search", { at: "right", half: 0 });
  const view = await mount(h(App.Provider, { value: app }, [h(DockArea, { area: "right" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[data-pane="search"] input[role=combobox]'));
  const pane = view.root.querySelector('[data-pane="search"]')!;
  assert.ok(pane.querySelector('[aria-label="Options for Search"]'), "a pane head, to drag it by and for its Options");
  const input = pane.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "move files to right bottom";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => !!pane.querySelector(".command-row"));
  await settled(() => input.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true }) as unknown as Event));
  assert.deepEqual(panesOf(app.state).place.files, { at: "right", half: 1 }, "the action ran");
  assert.ok(isShown(panesOf(app.state), "search"), "and Search stays open");
  assert.equal(view.root.querySelector<HTMLInputElement>('[data-pane="search"] input[role=combobox]')!.value, "move files to right bottom", "with its query");

  // The popup is the same search and still closes on a choice.
  app.store.set({ command: { chip: "Actions" } });
  const popup = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => popup.unmount());
  assert.ok(popup.root.querySelector('[role=dialog][aria-label="Search"]'));
  await settled(() => popup.root.querySelector<HTMLButtonElement>(".command-row")!.click());
  assert.equal(app.state.command, undefined);
});

test("Replace in files opens in its pane wherever it is, with the search it was opened with", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  app.movePane("replace", { at: "bottom", half: 1 });
  app.hidePane("replace");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  await settled(() => app.open({ kind: "replace", query: "needle" }));
  assert.equal(find(app.state.layout, tabId({ kind: "replace" })), undefined, "not a tab while it is docked");
  const pane = view.root.querySelector('.dock-area-bottom [data-pane="replace"]')!;
  assert.ok(pane.querySelector('[aria-label="Options for Replace in files"]'), "a page docked outside the editor gets a pane head");
  await until(() => [...pane.querySelectorAll<HTMLInputElement>("input")].some((i) => i.value === "needle"));
});

// A dialog (pairing QR, Grant, Allow pairing by email) or Search opened with a
// pane floating covers that pane, and one opened in a floating pane rises
// over the other floating panes, so the modal stays modal.
test("a dialog's scrim covers floating panes, and a floating pane with a dialog rises over the others", () => {
  const z = (file: string, selector: string) => {
    const css = readFileSync(file, "utf8");
    const at = css.indexOf(selector + " {");
    assert.ok(at >= 0, `${file} has no ${selector}`);
    return Number(/z-index:\s*(\d+)/.exec(css.slice(at, css.indexOf("}", at)))![1]);
  };
  const float = z("src/dock/panes.css", ".pane-float");
  const scrim = z("src/styles/controls.css", ".scrim");
  const rising = z("src/dock/panes.css", ".pane-float:has(.scrim)");
  assert.ok(scrim > float, `scrim ${scrim} is under a floating pane ${float}`);
  assert.ok(rising > float, `a floating pane with a dialog ${rising} stays among the others ${float}`);
  // Menus and toasts stay above a dialog, since a dialog opens them.
  assert.ok(scrim < z("src/styles/shell.css", ".toast-area") && scrim < z("src/styles/shell.css", ".menu"));
});

test("a terminal's input says how the keyboard leaves it, since it keeps Tab", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const id = (await app.openShell())!;
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const held = terminal(app, id, "shell");
  await new Promise<void>((r) => held.onReady(r));
  await until(() => !!held.term.textarea?.getAttribute("aria-describedby"));
  const input = held.term.textarea!;
  assert.equal(document.getElementById(input.getAttribute("aria-describedby")!)?.textContent, "Tab goes to the terminal. F6 moves to the next part of the window. Ctrl+Shift+F finds in its output. To have its output read, turn on Screen reader mode in Settings, Terminal.");
  // With it on, the line has no more to say of it.
  await settled(() => app.store.set({ screenReader: true }));
  assert.equal(document.getElementById(input.getAttribute("aria-describedby")!)?.textContent, "Tab goes to the terminal. F6 moves to the next part of the window. Ctrl+Shift+F finds in its output.");
});

test("Ctrl+Shift+F in a terminal opens Find in terminal on that terminal, and the program does not get it", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  await app.openShell();
  const first = (await app.openShell())!;
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const held = terminal(app, first, "shell");
  await new Promise<void>((r) => held.onReady(r));
  await until(() => !!held.term.textarea);
  const typed = () => host.calls.filter((c) => c.method === "term.input" && (c.params as { id: string }).id === first).length;
  const before = typed();
  const key = new window.KeyboardEvent("keydown", { key: "F", code: "KeyF", ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true }) as unknown as Event;
  await settled(() => held.term.textarea!.dispatchEvent(key));
  assert.ok(key.defaultPrevented);
  assert.deepEqual(app.state.command, { chip: "Everything", find: true, term: first });
  assert.equal(typed(), before);
});

test("a large paste into a terminal asks first, then reaches it whole, in pieces the host takes", { timeout: 20000 }, async (t) => {
  const { inputChunk, pasteAsk } = await import("../src/term/paste.ts");
  const { host, app } = await desk(t);
  const id = (await app.openShell())!;
  app.showPane("terminal");
  const view = await mount(areas(app));
  t.after(() => view.unmount());
  const held = terminal(app, id, "shell");
  await new Promise<void>((r) => held.onReady(r));
  await until(() => !!held.term.textarea);
  const sent = () => host.calls.filter((c) => c.method === "term.input" && (c.params as { id: string }).id === id).map((c) => (c.params as { data: string }).data);
  const paste = (text: string) => {
    const data = new window.DataTransfer();
    data.setData("text/plain", text);
    held.term.textarea!.dispatchEvent(new window.ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }) as unknown as Event);
  };
  // A line of 99 characters and a line break, 2,000 times, with an emoji across the first piece's end.
  const big = ("x".repeat(inputChunk - 1) + "😀") + ("y".repeat(99) + "\n").repeat(2000);
  assert.ok(big.length > pasteAsk);
  const before = sent().length;
  await settled(() => paste(big));
  assert.equal(sent().length, before, "nothing goes before the answer");
  const dialog = app.state.dialog as { kind: string; title: string; text: string; run: () => Promise<void> };
  assert.equal(dialog.title, "Paste this much?");
  assert.match(dialog.text, /^The paste is 232,769 characters on 2,001 lines\./);
  await settled(() => dialog.run());
  await until(() => sent().length > before);
  await until(() => sent().slice(before).join("").length >= big.length);
  const parts = sent().slice(before);
  assert.ok(parts.length > 1 && parts.every((p) => p.length <= inputChunk), "in pieces");
  assert.equal(parts.join(""), big.replace(/\n/g, "\r"), "whole and in order");
  assert.ok(!/[\uD800-\uDBFF]$/.test(parts[0]!), "no piece ends half a character");

  // A small paste goes at once.
  await settled(() => paste("echo hi\n"));
  await until(() => sent().at(-1) === "echo hi\r");
});

test("Find in a session's terminal that finds nothing offers its whole conversation, opened on the first message that says it", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  const s = host.addSession(app.state.projectId!, "Upload form");
  await settled(() => host.emit("session.changed", s));
  await until(() => !!app.state.sessions?.some((x) => x.id === s.id));
  const held = terminal(app, s.termId!, "claude");
  let told: (i: number, n: number) => void = () => {};
  held.onMatches = (l) => ((told = l), () => {});
  held.find = () => {};
  app.store.set({ command: { chip: "Everything", find: true, term: s.termId! } });
  const box = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => box.unmount());
  const field = box.root.querySelector<HTMLInputElement>("#find-term")!;
  await settled(() => ((field.value = " retry "), field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event)));
  await settled(() => told(0, 3));
  assert.ok(![...box.root.querySelectorAll("button")].some((b) => b.textContent === "Search the whole conversation"), "not while the terminal has it");
  await settled(() => told(-1, 0));
  await settled(() => button(box.root, "Search the whole conversation").click());
  assert.equal(app.state.command, undefined, "the box closes");
  const tab = app.state.layout.groups.flatMap((g) => g.tabs).find((x) => x.kind === "conversation");
  assert.deepEqual(tab, { kind: "conversation", projectId: s.projectId, conversationId: s.conversationId, title: "Upload form", find: "retry" });
});
