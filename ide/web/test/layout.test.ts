import { test } from "node:test";
import assert from "node:assert/strict";
import { closeTab, emptyLayout, fitGroups, groupsAllowed, landTab, openTab, parseLayout, splitRight, tabId, widthClass, type Tab } from "../src/app/layout.ts";
import { actionFor, doubleShift, type Key } from "../src/app/shortcuts.ts";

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
