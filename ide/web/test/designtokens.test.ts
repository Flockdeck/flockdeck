// Colours, spacing, type and radii come from tokens.css. A component's CSS
// or inline style that writes a colour, or a px value above the 2 px of a
// hairline or a focus ring, must be on the list below: a size of its own,
// such as a column's width, that no other component shares.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { allowedDesign } from "./designallow.ts";

const src = join(process.cwd(), "src");

function files(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) files(p, out);
    else out.push(p);
  }
  return out;
}

const colour = /#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?)\(/g;
// A literal px number, not one a template works out: `${n}px` is not one.
const px = /(?<![\w.$}-])(\d+(?:\.\d+)?)px\b/g;
const hairline = (n: number) => n <= 2;

/** What breaks the rule, as the list names it: "path prop value" for CSS, "path value" for code. */
export function designFindings(): string[] {
  const found = new Set<string>();
  for (const p of files(src)) {
    const at = relative(src, p).replaceAll("\\", "/");
    if (at === "styles/tokens.css") continue;
    if (p.endsWith(".css")) {
      const css = readFileSync(p, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
      for (const m of css.matchAll(/([a-z-]+)\s*:\s*([^;{}]+);/g)) {
        const [, prop, value] = m;
        if (prop!.startsWith("--")) continue;
        for (const c of value!.matchAll(colour)) found.add(`${at} ${prop} ${c[0]}`);
        for (const n of value!.matchAll(px)) if (!hairline(Number(n[1]))) found.add(`${at} ${prop} ${n[0]}`);
      }
    } else if (/\.tsx?$/.test(p)) {
      const code = readFileSync(p, "utf8");
      for (const c of code.matchAll(colour)) found.add(`${at} ${c[0]}`);
      for (const n of code.matchAll(px)) if (!hairline(Number(n[1]))) found.add(`${at} ${n[0]}`);
    }
  }
  return [...found].sort();
}

test("components take colours and sizes from tokens, or the list allows them", () => {
  const found = designFindings();
  const allowed = new Set(allowedDesign);
  const fresh = found.filter((f) => !allowed.has(f));
  assert.deepEqual(fresh, [], "Use a token from tokens.css, or add the value to test/designallow.ts if it is the component's own size");
  // The list shrinks as values become tokens: an entry nothing uses goes.
  const stale = allowedDesign.filter((a) => !found.includes(a));
  assert.deepEqual(stale, [], "Take these from test/designallow.ts: nothing writes them now");
});
