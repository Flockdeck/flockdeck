// A failed assert.equal, strictEqual or deepEqual prints both values, and on
// a DOM node node's assert inspects it whole, its window and document with
// it: one such failure grew a test process past 20 GB. Tests compare nodes
// with assert.ok(a === b, message). This reads every test file and finds
// those asserts with a node the DOM's own lookups return as an argument. It
// knows the DOM's lookups and the tests' button(), not other helpers: for
// those, scripts/guard.mjs has assert refuse a node when the test runs.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import assert from "node:assert/strict";

const call = /\bassert\.(?:equal|notEqual|strictEqual|notStrictEqual|deepEqual|notDeepEqual|deepStrictEqual|notDeepStrictEqual)\(/g;
// An argument whose last step gives a node, or a list of them.
const nodeProp = /\.(?:activeElement|firstElementChild|lastElementChild|parentElement|nextElementSibling|previousElementSibling|body|documentElement)$/;
const nodeCall = /(?:\.|\b)(?:querySelector|querySelectorAll|getElementById|getElementsByClassName|getElementsByTagName|closest|button|elementFromPoint|createElement|cloneNode|item)$/;

/** From the "(" at open, the index of its ")", skipping strings and templates. */
function closing(code: string, open: number): number {
  let depth = 0;
  for (let i = open; i < code.length; i++) {
    const c = code[i]!;
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < code.length && code[i] !== c; i++) if (code[i] === "\\") i++;
    } else if (c === "(" || c === "[" || c === "{") depth++;
    else if (c === ")" || c === "]" || c === "}") {
      if (--depth === 0) return i;
    }
  }
  return -1;
}

/** The arguments between open and close, split at their own commas. */
function args(code: string, open: number, close: number): string[] {
  const out: string[] = [];
  let from = open + 1;
  for (let i = open + 1; i < close; i++) {
    const c = code[i]!;
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < close && code[i] !== c; i++) if (code[i] === "\\") i++;
    } else if (c === "(" || c === "[" || c === "{") i = closing(code, i);
    else if (c === ",") {
      out.push(code.slice(from, i));
      from = i + 1;
    }
  }
  out.push(code.slice(from, close));
  return out.map((a) => a.trim());
}

/** Whether an argument is, by its last step, a DOM node or a list of them. */
function isNode(arg: string): boolean {
  const a = arg.replace(/(\s+as\s+[\w<>[\]., |]+|!)+$/, "").trim();
  if (nodeProp.test(a)) return true;
  if (a.startsWith("[...") && a.endsWith("]")) return isNode(a.slice(4, -1));
  if (!a.endsWith(")")) return false;
  // The call's own "(": the last top-level one.
  let depth = 0;
  for (let i = a.length - 1; i >= 0; i--) {
    if (a[i] === ")") depth++;
    else if (a[i] === "(" && --depth === 0) return nodeCall.test(a.slice(0, i));
  }
  return false;
}

/** The asserts in a file that compare a DOM node, as file:line. */
export function nodeAsserts(file: string, code: string): string[] {
  const found: string[] = [];
  for (const m of code.matchAll(call)) {
    const open = m.index + m[0].length - 1;
    const close = closing(code, open);
    if (close < 0) continue;
    if (args(code, open, close).slice(0, 2).some(isNode)) found.push(`${file}:${code.slice(0, m.index).split("\n").length}`);
  }
  return found;
}

test("no test compares a DOM node with an assert that prints it", () => {
  const dir = join(process.cwd(), "test");
  const found = readdirSync(dir)
    .filter((f) => f.endsWith(".ts") && f !== "domasserts.test.ts")
    .flatMap((f) => nodeAsserts(f, readFileSync(join(dir, f), "utf8")));
  assert.deepEqual(found, []);
});

test("the guard finds a node compared by equal, and lets a node's text and a boolean go", () => {
  const code = [
    "assert.equal(document.activeElement, x);",
    "assert.strictEqual(view.root.querySelector('b, i')!, y);",
    "assert.deepEqual([...root.querySelectorAll('li')], []);",
    "assert.equal(button(root, \"Save (all)\"), b);",
    "assert.notEqual(null, el.closest('[aria-live]'));",
    "assert.equal(root.getElementsByTagName('li').item(0), y);",
    "assert.equal(view.root.querySelector('b')!.textContent, 'x');",
    "assert.ok(document.activeElement === x);",
    "assert.equal(document.activeElement === x, true);",
    "assert.equal(f(document.activeElement), 1);",
  ].join("\n");
  assert.deepEqual(nodeAsserts("t.ts", code), ["t.ts:1", "t.ts:2", "t.ts:3", "t.ts:4", "t.ts:5", "t.ts:6"]);
});
