import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { CodeStep } from "../src/pair/CodeStep.tsx";

const props = { machine: "build-01", code: "8K2M QH7D", onMatches() {}, onDoesNotMatch() {} };
const matches = (html: string) => html.match(/<button[^>]*>It matches<\/button>/)?.[0] ?? "";

test("a machine with a name you already use cannot be accepted until the warning is acknowledged", () => {
  const html = render(h(CodeStep, { ...props, sameName: true }));
  assert.match(html, /different identity/);
  assert.match(html, /type="checkbox"/);
  assert.match(matches(html), /disabled/);
  assert.match(matches(html), /title="Tick the box above first/);
});

test("a new name has no warning and can be accepted at once", () => {
  const html = render(h(CodeStep, { ...props, sameName: false }));
  assert.doesNotMatch(html, /different identity/);
  assert.doesNotMatch(html, /type="checkbox"/);
  assert.doesNotMatch(matches(html), /disabled/);
});
