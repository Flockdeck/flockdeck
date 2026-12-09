import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { Splitter } from "../src/app/bits.tsx";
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
