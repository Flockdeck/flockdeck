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
    ["dim", "tty"], ["y", "pn"], ["bad", "pn"], ["on-bl", "bl"], ["on-y", "y"], ["lk", "bg"],
    ["on-primary", "on-primary-bg"], ["on-primary-bad", "on-primary-bg"], ["err-tx", "err-bg"],
  ]);
});

test("control edges reach 3 to 1", () => {
  atLeast(3, [["ctl", "ed"], ["ctl", "bg"]]);
});
