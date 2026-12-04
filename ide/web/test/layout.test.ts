import { test } from "node:test";
import assert from "node:assert/strict";
import { closeTab, emptyLayout, groupsAllowed, oneGroup, openTab, parseLayout, splitRight, tabId, widthClass, type Tab } from "../src/app/layout.ts";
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
  assert.equal(oneGroup(l).groups[0]!.tabs.length, 4);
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

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("a focused terminal keeps every key but the app's Alt keys", () => {
  assert.equal(actionFor(key("KeyP", { ctrlKey: true }), "terminal", false), undefined);
  assert.equal(actionFor(key("Escape"), "terminal", false), undefined);
  assert.equal(actionFor(key("F1"), "terminal", false), undefined);
  assert.deepEqual(actionFor(key("Digit0", { altKey: true }), "terminal", false), { type: "dock" });
  assert.deepEqual(actionFor(key("KeyJ", { altKey: true }), "terminal", false), { type: "waiting", step: 1 });
  assert.deepEqual(actionFor(key("KeyP", { ctrlKey: true }), "other", false), { type: "commandBox" });
  assert.deepEqual(actionFor(key("KeyP", { metaKey: true }), "other", true), { type: "commandBox" });
  assert.equal(actionFor(key("KeyS", { ctrlKey: true }), "other", false), undefined);
});

test("shift twice, with nothing between", () => {
  const twice = doubleShift();
  const shift = key("ShiftLeft", { key: "Shift", shiftKey: true });
  assert.equal(twice(shift, 0), false);
  assert.equal(twice(shift, 100), true);
  assert.equal(twice(shift, 200), false);
  twice(key("KeyA"), 250);
  assert.equal(twice(shift, 300), false);
});
