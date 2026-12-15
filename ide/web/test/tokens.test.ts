import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// The tests run compiled from .test-out, with ide/web as the working directory.
const css = readFileSync(join(process.cwd(), "src", "styles", "tokens.css"), "utf8");

function token(name: string): string {
  const m = css.match(new RegExp(`--${name}:\\s*(#[0-9a-f]{6})\\b`, "i"));
  assert.ok(m?.[1], `token --${name} is missing`);
  return m[1];
}

function luminance(hex: string): number {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
}

function ratio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi! + 0.05) / (lo! + 0.05);
}

function atLeast(min: number, pairs: [string, string][]) {
  for (const [fg, bg] of pairs) {
    const r = ratio(token(fg), token(bg));
    assert.ok(r >= min, `--${fg} on --${bg} is ${r.toFixed(2)}`);
  }
}

test("text pairs reach 4.5 to 1", () => {
  atLeast(4.5, [
    ["tx", "pn"], ["mu", "pn"], ["mu-sel", "sel"], ["mu-sel", "res"], ["mu", "ed"], ["mu", "cur"],
    ["y", "pn"], ["bad", "pn"], ["on-bl", "bl"], ["on-y", "y"], ["lk", "bg"],
    ["on-primary", "on-primary-bg"], ["on-primary-bad", "on-primary-bg"],
    // Blame's lines not committed; the list rows of history and the git log,
    // selected or under the pointer; diff line numbers; menu items in focus.
    ["com", "ed"], ["mu", "itemon"], ["mu", "bg"], ["mu", "add"], ["mu", "del"], ["chg", "ed"], ["lk", "pn"], ["mu", "hov"], ["bad", "hov"], ["tx", "toast"],
    // Comments on the current line and in a diff's added and removed lines;
    // an error in a selected row.
    ["com", "cur"], ["com", "add"], ["com", "del"], ["com", "pn"], ["bad", "sel"], ["bad", "res"],
  ]);
});

test("control edges and the focus ring reach 3 to 1", () => {
  atLeast(3, [["ctl", "ed"], ["ctl", "bg"], ["ctl", "pn"]]);
  // The ring on each surface a focusable thing sits on: pages, bars, list rows
  // selected or under the pointer, and the added and removed lines of a diff.
  atLeast(3, [["bl", "bg"], ["bl", "ed"], ["bl", "pn"], ["bl", "itemon"], ["bl", "hov"], ["bl", "add"], ["bl", "del"]]);
});

test("secondary text in a row on the selected fill is --mu-sel, which reads at 4.5 to 1 there", () => {
  const shell = readFileSync(join(process.cwd(), "src", "styles", "shell.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  const colour = (selector: string) => {
    const rule = [...shell.matchAll(/([^{}]+)\{([^}]*)\}/g)].find((m) => m[1]!.split(",").some((x) => x.trim() === selector));
    return rule?.[2]!.match(/(?:^|;|\s)color:\s*var\(--([a-z-]+)\)/)?.[1];
  };
  // A picked commit of the git log or a picked change, and the debugger's current frame.
  for (const selector of [".change.is-selected .list-line", ".change.is-selected .muted", ".debug-frames button.on .muted"]) assert.equal(colour(selector), "mu-sel", selector);
  assert.ok(ratio(token("mu"), token("sel")) < 4.5, "--mu would not do");
});
