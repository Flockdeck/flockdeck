// Tabs and editor groups: opening, pinning, closing, moving and splitting
// tabs, and the tab strip too long for its group.
import { clipboard, mount, settled, until, window, button } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { emptyLayout, groupsAllowed, tabId, widthClass, type Tab, type Layout } from "../src/app/layout.ts";
import { closeTab, fitGroups, landTab, openTab, parseLayout, splitRight, isPinned, pinTab, tabsToClose, unsplit, unsplitAll, moveToGroup } from "../src/app/tabMoves.ts";
import { actionFor, doubleShift, type Key } from "../src/app/shortcuts.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { tabMenu, TabRow } from "../src/app/TabStrip.tsx";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { DockArea, PaneLayer } from "../src/dock/Panes.tsx";
import { reference } from "../src/files/ops.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { comboLabel, refused } from "../src/settings/model.ts";

const file = (path: string): Tab => ({ kind: "file", path, checkout: "" });
const session: Tab = { kind: "session", sessionId: "s1" };

test("sessions go left and files go right", () => {
  let l = openTab(emptyLayout(), file("a.ts"));
  l = openTab(l, session);
  l = openTab(l, file("b.ts"));
  assert.deepEqual(l.groups.map((g) => g.tabs.map(tabId)), [["session:s1"], ["file::a.ts", "file::b.ts"]]);
  assert.equal(l.focused, 1);
});

test("opening a tab twice focuses it, and one group is kept when only one fits", () => {
  let l = openTab(emptyLayout(), session, 1);
  l = openTab(l, file("a.ts"), 1);
  l = openTab(l, session, 1);
  assert.equal(l.groups.length, 1);
  assert.equal(l.groups[0]!.tabs.length, 2);
  assert.equal(l.groups[0]!.active, 0);
});

// The place stayed on the tab: showing the tab again took the cursor back to
// it, and opening that place again did not move the cursor.
test("a file tab lets go of the place it was opened at once the cursor is there", () => {
  const at: Tab = { kind: "file", path: "a.ts", checkout: "", line: 12, col: 5 };
  let l = openTab(openTab(emptyLayout(), session), at);
  l = landTab(l, tabId(at));
  assert.deepEqual(l.groups[1]!.tabs[0], file("a.ts"));
  assert.equal(l.focused, 1);
  assert.equal(landTab(l, tabId(at)), l, "nothing to let go of");
  assert.equal(landTab(l, "session:s1"), l);
  l = openTab(l, at);
  assert.deepEqual(l.groups[1]!.tabs[0], at, "the same place again");
});

test("closing the last tab of a group removes the group", () => {
  let l = openTab(openTab(emptyLayout(), session), file("a.ts"));
  l = closeTab(l, "file::a.ts");
  assert.equal(l.groups.length, 1);
  l = closeTab(l, "session:s1");
  assert.deepEqual(l, emptyLayout());
});

test("split right makes at most three groups, and a narrow window draws one", () => {
  let l = emptyLayout();
  for (const p of ["a", "b", "c", "d"]) l = openTab(l, file(p));
  l = splitRight(l, "file::d");
  l = splitRight(l, "file::c");
  assert.equal(l.groups.length, 3);
  assert.equal(splitRight(l, "file::a").groups.length, 3);
  assert.equal(fitGroups(l, 1).layout.groups[0]!.tabs.length, 4);
});

test("a stored layout that is not usable is dropped", () => {
  assert.deepEqual(parseLayout("{nonsense"), emptyLayout());
  assert.deepEqual(parseLayout(null), emptyLayout());
  const l = openTab(emptyLayout(), file("a"));
  assert.deepEqual(parseLayout(JSON.stringify(l)), l);
});

test("breakpoints", () => {
  assert.deepEqual([1920, 1440, 1100, 900, 390].map(widthClass), ["wide", "full", "medium", "narrow", "phone"]);
  assert.equal(groupsAllowed("narrow"), 1);
});

// A phone turned on its side is wider than a phone, and stays one; a desktop
// window or a tablet of that size gets the desk.
test("a touch screen with a phone's short side is a phone whichever way it is turned", () => {
  assert.equal(widthClass({ width: 844, height: 390, touch: true }), "phone");
  assert.equal(widthClass({ width: 390, height: 844, touch: true }), "phone");
  assert.equal(widthClass({ width: 844, height: 390, touch: false }), "narrow");
  assert.equal(widthClass({ width: 1180, height: 820, touch: true }), "medium");
  assert.equal(widthClass({ width: 1440, height: 400, touch: false }), "full");
});

test("a window with a mouse keeps the desk under 700 px, as at 200% zoom; a touch screen there is a phone", () => {
  // 1280 by 720 at 200%.
  assert.equal(widthClass({ width: 640, height: 360, touch: false }), "narrow");
  assert.equal(widthClass({ width: 400, height: 900, touch: false }), "narrow");
  assert.equal(widthClass({ width: 650, height: 900, touch: true }), "phone");
});

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("a focused terminal keeps every key but the app's Alt keys", () => {
  assert.equal(actionFor(key("KeyP", { ctrlKey: true }), "terminal", false), undefined);
  assert.equal(actionFor(key("Escape"), "terminal", false), undefined);
  assert.equal(actionFor(key("F1"), "terminal", false), undefined);
  assert.deepEqual(actionFor(key("Digit0", { altKey: true }), "terminal", false), { type: "dock" });
  assert.deepEqual(actionFor(key("KeyJ", { altKey: true }), "terminal", false), { type: "waiting", step: 1 });
  assert.deepEqual(actionFor(key("KeyP", { ctrlKey: true }), "other", false), { type: "commandBox", chip: "Everything" });
  assert.deepEqual(actionFor(key("KeyP", { metaKey: true }), "other", true), { type: "commandBox", chip: "Everything" });
  assert.deepEqual(actionFor(key("Digit7", { altKey: true }), "terminal", false), { type: "tool", tool: "structure" });
  assert.equal(actionFor(key("KeyS", { ctrlKey: true }), "other", false), undefined);
});

test("Go to symbol opens the search on symbols, also from the editor, and can be rebound", () => {
  assert.deepEqual(actionFor(key("KeyN", { altKey: true, shiftKey: true }), "editor", false), { type: "commandBox", chip: "Symbols" });
  assert.equal(actionFor(key("KeyN", { altKey: true, shiftKey: true }), "terminal", false), undefined);
  const changed = { goToSymbol: "Mod+KeyE" };
  assert.deepEqual(actionFor(key("KeyE", { ctrlKey: true }), "other", false, changed), { type: "commandBox", chip: "Symbols" });
  assert.equal(actionFor(key("KeyN", { altKey: true, shiftKey: true }), "other", false, changed), undefined);
});

test("Alt+J and Alt+K reach the waiting sessions from a focused editor too, whose occurrence keys are Alt+G", () => {
  assert.deepEqual(actionFor(key("KeyJ", { altKey: true }), "editor", false), { type: "waiting", step: 1 });
  assert.deepEqual(actionFor(key("KeyJ", { altKey: true, shiftKey: true }), "editor", false), { type: "session", step: 1 });
  assert.equal(actionFor(key("KeyG", { altKey: true }), "editor", false), undefined);
  assert.deepEqual(actionFor(key("KeyK", { altKey: true }), "editor", false), { type: "waiting", step: -1 });
  assert.deepEqual(actionFor(key("KeyJ", { altKey: true }), "other", false), { type: "waiting", step: 1 });
});

test("shift twice, with nothing between", () => {
  const twice = doubleShift();
  const shift = key("ShiftLeft", { key: "Shift", shiftKey: true });
  assert.equal(twice.press(shift, 0), false);
  assert.equal(twice.press(shift, 100), true);
  assert.equal(twice.press(shift, 200), false);
  twice.press(key("KeyA"), 250);
  assert.equal(twice.press(shift, 300), false);
  assert.equal(twice.press({ ...shift, repeat: true }, 350), false, "a held Shift");
  // Shift+click, then Shift again, as when extending a selection.
  twice.press(shift, 1000);
  twice.click();
  assert.equal(twice.press(shift, 1100), false);
});

test("a window with room for fewer groups draws the extra ones as its last", () => {
  let l = emptyLayout();
  for (const p of ["a", "b", "c", "d"]) l = openTab(l, file(p));
  l = splitRight(l, "file::d");
  l = splitRight(l, "file::c");
  // Three groups, from a wide window, drawn at medium width.
  const room = groupsAllowed(widthClass(1200));
  assert.equal(room, 2);
  const fit = fitGroups(l, room);
  assert.equal(fit.merged, 1);
  assert.equal(fit.layout.groups.length, 2);
  assert.deepEqual(fit.layout.groups[0]!.tabs, l.groups[0]!.tabs);
  assert.deepEqual(fit.layout.groups[1]!.tabs.map(tabId), [...l.groups[1]!.tabs, ...l.groups[2]!.tabs].map(tabId));
  assert.equal(fit.layout.ratios.length, 2);
  // The focused group's tab is the one on show in the merged one.
  const focused = { ...l, focused: 2 };
  const shown = fitGroups(focused, 2).layout;
  assert.equal(shown.focused, 1);
  assert.equal(tabId(shown.groups[1]!.tabs[shown.groups[1]!.active]!), tabId(l.groups[2]!.tabs[l.groups[2]!.active]!));
  // With room for all, nothing changes.
  assert.equal(fitGroups(l, 3).layout, l);
});

const ids = (l: Layout, g = 0) => l.groups[g]!.tabs.map((t) => (t.kind === "file" ? t.path : t.kind));

async function desk(t: { after(f: () => unknown): void }, files: Record<string, string> = { "a.ts": "a\n", "b.ts": "b\n", "c.ts": "c\n" }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { host, p, app };
}

test("a pinned tab moves first, new tabs open after the pinned ones, and the pin is kept across a reload", () => {
  let l = ["a", "b", "c"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = pinTab(l, tabId(file("c")), true);
  assert.deepEqual(ids(l), ["c", "a", "b"]);
  assert.ok(isPinned(l, tabId(file("c"))));
  l = openTab({ ...l, groups: [{ ...l.groups[0]!, active: 0 }] }, file("d"));
  assert.deepEqual(ids(l), ["c", "d", "a", "b"], "beside the pinned tab, not before it");
  assert.deepEqual(parseLayout(JSON.stringify(l)).groups[0]!.pinned, [tabId(file("c"))]);
  l = pinTab(l, tabId(file("c")), false);
  assert.ok(!isPinned(l, tabId(file("c"))));
  assert.equal(l.groups[0]!.pinned, undefined);
});

test("Close others, all, to the right and unmodified keep the pinned tabs", () => {
  let l = ["a", "b", "c", "d"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = pinTab(l, tabId(file("a")), true);
  const strip = l.groups[0]!.tabs;
  const at = tabId(file("b"));
  const unsaved = (t: Tab) => t.kind === "file" && t.path === "d";
  const names = (xs: string[]) => xs.map((x) => x.split(":").at(-1));
  assert.deepEqual(names(tabsToClose(l, strip, at, "others", unsaved)), ["c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "all", unsaved)), ["b", "c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "right", unsaved)), ["c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "unmodified", unsaved)), ["b", "c"]);
});

test("Unsplit puts a group's tabs into the one beside it, and Unsplit all makes one group", () => {
  let l = ["a", "b", "c"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = splitRight(l, tabId(file("c")));
  l = splitRight(l, tabId(file("b")));
  assert.equal(l.groups.length, 3);
  const one = unsplit(l, 2);
  assert.equal(one.groups.length, 2);
  assert.deepEqual(ids(one, 1), ["b", "c"], "the last group goes into the one to its left, after its tabs");
  const first = unsplit(l, 0);
  assert.deepEqual(ids(first, 0), ["a", "b"], "the first group goes into the one to its right, before its tabs");
  const all = unsplitAll(l);
  assert.equal(all.groups.length, 1);
  assert.deepEqual(ids(all).sort(), ["a", "b", "c"]);
});

test("the tab menu closes many tabs with one question for unsaved ones, pins, and unsplits", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  for (const p of ["a.ts", "b.ts", "c.ts"]) await settled(() => app.openFile(p));
  const strip = () => app.state.layout.groups[0]!.tabs;
  const item = (tab: Tab, label: string) => tabMenu(app, tab, strip()).find((i) => i.label === label)!;
  item(file("a.ts"), "Pin tab").run();
  assert.ok(isPinned(app.state.layout, tabId(file("a.ts"))));
  assert.ok(item(file("a.ts"), "Unpin tab"));
  item(file("b.ts"), "Close all").run();
  await settled();
  assert.deepEqual(ids(app.state.layout).sort(), ["a.ts"], "the pinned tab stays");
  assert.equal(app.state.dialog, undefined);
  await settled(() => app.openFile("b.ts"));
  app.split(tabId(file("b.ts")));
  assert.equal(app.state.layout.groups.length, 2);
  item(file("b.ts"), "Unsplit").run();
  assert.equal(app.state.layout.groups.length, 1);
});

test("Select in Files opens the file's folders in Files and selects its row; Alt+F1 asks for it", { timeout: 20000 }, async (t) => {
  assert.deepEqual(actionFor(key("F1", { key: "F1", altKey: true }), "editor", false), { type: "selectInFiles" });
  assert.deepEqual(actionFor(key("F1", { key: "F1", altKey: true, metaKey: true }), "editor", true), { type: "selectInFiles" });
  const { app } = await desk(t, { "a.ts": "a\n", "src/deep/b.ts": "b\n" });
  app.hidePane("files");
  const view = await mount(h(App.Provider, { value: app }, [h(DockArea, { area: "left" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  await settled(() => app.openFile("src/deep/b.ts"));
  await settled(() => app.selectInFiles(file("src/deep/b.ts") as { path: string; checkout: string }));
  assert.ok(app.paneShown("files"));
  await until(() => (document.activeElement as HTMLElement | null)?.dataset?.path === "src/deep/b.ts");
  const rows = [...view.root.querySelectorAll<HTMLElement>(".tree-row[data-path]")].map((r) => r.dataset.path);
  assert.deepEqual(rows, ["", "src", "src/deep", "src/deep/b.ts", "a.ts"], "the project, then the folders opened down to the file");
});

test("Copy reference copies path:line, or the lines selected, and Copy path the path", { timeout: 20000 }, async (t) => {
  assert.equal(reference("src/a.ts", 12), "src/a.ts:12");
  assert.equal(reference("src/a.ts", 3, 5), "src/a.ts:3-5");
  const written = clipboard(t, async () => "");
  const { app } = await desk(t);
  await settled(() => app.openFile("b.ts"));
  app.store.set({ cursor: { line: 1, col: 1 }, command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "copy reference";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const row = [...view.root.querySelectorAll<HTMLButtonElement>(".command-row")].find((r) => r.textContent?.includes("Copy reference"))!;
  await settled(() => row.click());
  await until(() => written.length > 0);
  assert.deepEqual(written, ["b.ts:1"]);
  const copyPath = tabMenu(app, file("b.ts"), app.state.layout.groups[0]!.tabs).find((i) => i.label === "Copy path")!;
  await settled(() => copyPath.run());
  await until(() => written.length > 1);
  assert.equal(written[1], "b.ts");
});

test("a tab strip too long for its group scrolls with the wheel and lists every tab behind a button", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const proto = window.HTMLElement.prototype as unknown as object;
  const was = { sw: Object.getOwnPropertyDescriptor(proto, "scrollWidth"), cw: Object.getOwnPropertyDescriptor(proto, "clientWidth") };
  Object.defineProperty(proto, "scrollWidth", { configurable: true, get: () => 900 });
  Object.defineProperty(proto, "clientWidth", { configurable: true, get: () => 300 });
  t.after(() => {
    delete (proto as Record<string, unknown>).scrollWidth;
    delete (proto as Record<string, unknown>).clientWidth;
    if (was.sw) Object.defineProperty(proto, "scrollWidth", was.sw);
    if (was.cw) Object.defineProperty(proto, "clientWidth", was.cw);
  });
  const tabs: Tab[] = [
    { kind: "file", path: "a.ts", checkout: "" },
    { kind: "file", path: "b.ts", checkout: "" },
  ];
  const picked: Tab[] = [];
  const view = await mount(h(App.Provider, { value: app }, h(TabRow, { tabs, onSelect: (x: Tab) => void picked.push(x), children: h("span", {}, "tabs") })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".tabs-all"));
  const strip = view.root.querySelector<HTMLElement>(".tabs")!;
  await settled(() => strip.dispatchEvent(new window.WheelEvent("wheel", { deltaY: 60, bubbles: true, cancelable: true }) as unknown as Event));
  assert.equal(strip.scrollLeft, 60, "the wheel scrolls the strip sideways");
  await settled(() => view.root.querySelector<HTMLButtonElement>(".tabs-all")!.click());
  await settled(() => button(view.root, "b.ts").click());
  assert.deepEqual(picked, [tabs[1]]);
});

test("a tab moves to the group beside it, which shows it, and its own group closes once empty", () => {
  const f = (path: string): Tab => ({ kind: "file", path, checkout: "" });
  const l: Layout = { groups: [{ tabs: [f("a"), f("b")], active: 0, pinned: [tabId(f("b"))] }, { tabs: [f("c")], active: 0 }], focused: 0, ratios: [1, 1] };
  const paths = (g: Layout["groups"][number]) => g.tabs.map((t) => (t as { path: string }).path);
  const moved = moveToGroup(l, tabId(f("b")), 1);
  // Pinned, so it stays pinned, first in its new group, and shown.
  assert.deepEqual(moved.groups.map(paths), [["a"], ["b", "c"]]);
  assert.deepEqual(moved.groups[1]!.pinned, [tabId(f("b"))]);
  assert.equal(moved.groups[1]!.active, 0);
  assert.equal(moved.focused, 1);
  const emptied = moveToGroup(l, tabId(f("c")), 0);
  assert.equal(emptied.groups.length, 1);
  assert.deepEqual(paths(emptied.groups[0]!), ["a", "b", "c"]);
  assert.equal(emptied.groups[0]!.active, 2);
  assert.equal(emptied.focused, 0);
});

test("Ctrl+\\ (Cmd+\\ on a Mac) splits the tab on screen to the right, or says why it cannot", async (t) => {
  const key = (mac: boolean) => ({ code: "Backslash", key: "\\", altKey: false, ctrlKey: !mac, metaKey: mac, shiftKey: false });
  assert.deepEqual(actionFor(key(false), "editor", false), { type: "splitRight" });
  assert.deepEqual(actionFor(key(true), "other", true), { type: "splitRight" });
  assert.equal(actionFor(key(false), "terminal", false), undefined, "a terminal keeps Ctrl+\\");
  assert.equal(comboLabel("Mod+Backslash", false), "Ctrl+\\");
  assert.equal(refused("splitRight", "Alt+Backslash", undefined, false), "A backslash goes with Ctrl alone.");

  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  const f = (path: string): Tab => ({ kind: "file", path, checkout: "" });
  app.store.set({ width: "full" });
  app.setLayout({ groups: [{ tabs: [f("a")], active: 0 }], focused: 0, ratios: [1] });
  app.splitFocused();
  assert.equal(app.state.layout.groups.length, 1);
  assert.match(app.state.toast?.text ?? "", /needs another tab/);
  app.setLayout({ groups: [{ tabs: [f("a"), f("b")], active: 1 }], focused: 0, ratios: [1] });
  app.splitFocused();
  assert.deepEqual(app.state.layout.groups.map((g) => g.tabs.map((x) => (x as { path: string }).path)), [["a"], ["b"]]);
  app.setLayout({ groups: [{ tabs: [f("a"), f("c")], active: 0 }, { tabs: [f("b")], active: 0 }], focused: 0, ratios: [1, 1] });
  app.splitFocused();
  assert.equal(app.state.layout.groups.length, 2, "a full window holds two groups");
  assert.match(app.state.toast?.text ?? "", /no room/);
});
