import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { Splitter } from "../src/app/bits.tsx";
import { refocus } from "../src/controls/opener.ts";
import { tabTarget } from "../src/controls/Surfaces.tsx";

const noop = () => {};

test("a focusable separator says its value, so a screen reader can announce it", () => {
  const html = render(h(Splitter, { axis: "x", label: "Tool window width", now: 262.4, min: 0, max: 1280, onDrag: noop }));
  assert.match(html, /role="separator"/);
  assert.match(html, /aria-valuenow="262"/);
  assert.match(html, /aria-valuemin="0"/);
  assert.match(html, /aria-valuemax="1280"/);
});

test("a separator's maximum is never below its value", () => {
  const html = render(h(Splitter, { axis: "y", label: "Terminal height", now: 300, min: 96, max: 200, onDrag: noop }));
  assert.match(html, /aria-valuemax="300"/);
});

test("Tab at the last control of a modal dialog goes to the first, and Shift+Tab the other way", () => {
  const items = ["a", "b", "c"];
  assert.equal(tabTarget(items, "c", "root", false), "a");
  assert.equal(tabTarget(items, "a", "root", true), "c");
  assert.equal(tabTarget(items, "root", "root", true), "c");
});

test("Tab between controls inside a modal dialog is left to the browser", () => {
  const items = ["a", "b", "c"];
  assert.equal(tabTarget(items, "a", "root", false), undefined);
  assert.equal(tabTarget(items, "b", "root", true), undefined);
});

test("focus that is outside the dialog's controls is brought back in", () => {
  const items = ["a", "b"];
  assert.equal(tabTarget(items, "page", "root", false), "a");
  assert.equal(tabTarget(items, "page", "root", true), "b");
});

test("a dialog with nothing to focus swallows Tab", () => {
  assert.equal(tabTarget([], "root", "root", false), "none");
});

import { h as hh } from "preact";
import { Tab, closesTab } from "../src/controls/Rows.tsx";
import { restoreTarget } from "../src/app/dockfocus.ts";

test("a tab closes on Delete or a middle click, and on nothing else", () => {
  assert.equal(closesTab({ key: "Delete" }), true);
  assert.equal(closesTab({ button: 1 }), true);
  assert.equal(closesTab({ key: "Enter" }), false);
  assert.equal(closesTab({ button: 0 }), false);
  assert.equal(closesTab({ button: 2 }), false);
});

test("a tab's close button is out of the accessibility tree and the Tab order, and the tab names its key", () => {
  const html = render(hh(Tab, { title: "main.go", selected: true, onClose() {} }));
  assert.match(html, /<button type="button" aria-hidden="true" tabindex="-1">/);
  assert.doesNotMatch(html, /aria-label="Close/);
  assert.match(html, /role="tab"[^>]*aria-keyshortcuts="Delete"/);
});

test("a tab with nothing to close has no close button and no shortcut", () => {
  const html = render(hh(Tab, { title: "Usages", selected: false }));
  assert.doesNotMatch(html, /aria-hidden/);
  assert.doesNotMatch(html, /aria-keyshortcuts/);
});

test("focus goes back to the control that had it, or else to the editor", () => {
  const el = (isConnected: boolean) => ({ isConnected, focus() {} });
  const a = el(true);
  const b = el(true);
  assert.equal(restoreTarget(a, b), a);
  assert.equal(restoreTarget(el(false), b), b);
  assert.equal(restoreTarget(null, b), b);
  assert.equal(restoreTarget(el(false), el(false)), undefined);
  assert.equal(restoreTarget(null, null), undefined);
});

test("lost focus goes to the first candidate that can take it, asked after the redraw, and focus in use stays put", () => {
  const g = globalThis as any;
  const taken: string[] = [];
  const el = (name: string, disabled = false) => ({ isConnected: true, matches: () => disabled, focus: () => taken.push(name) }) as unknown as HTMLElement;
  g.requestAnimationFrame = (f: () => void) => f();
  g.document = { body: el("body"), querySelector: () => el("found") };
  try {
    g.document.activeElement = g.document.body;
    refocus(g.document.body, el("gone-grey", true), ".next");
    g.document.activeElement = el("elsewhere");
    refocus(".next");
    g.document.activeElement = el("just-greyed", true);
    refocus(el("textarea"));
    g.document.activeElement = g.document.body;
    refocus(() => undefined, () => el("drawn"));
    assert.deepEqual(taken, ["found", "textarea", "drawn"]);
  } finally {
    delete g.document;
    delete g.requestAnimationFrame;
  }
});
