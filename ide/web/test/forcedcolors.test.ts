import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

// The tests run compiled from .test-out, with ide/web as the working directory.
const src = join(process.cwd(), "src");
const sheets = (readdirSync(src, { recursive: true }) as string[]).filter((f) => f.endsWith(".css")).map((f) => readFileSync(join(src, f), "utf8"));
const base = readFileSync(join(src, "styles", "base.css"), "utf8");

/** The rules inside the forced-colors block of base.css. */
function forced(): string {
  const at = base.indexOf("@media (forced-colors: active)");
  assert.ok(at >= 0, "base.css has a forced-colors block");
  let depth = 0;
  for (let i = base.indexOf("{", at); i < base.length; i++) {
    if (base[i] === "{") depth++;
    else if (base[i] === "}" && --depth === 0) return base.slice(at, i);
  }
  return "";
}

// A contrast theme takes fills and coloured borders away, so every way the
// stylesheets mark a chosen control, and the state dots, has a rule there.
test("under a high-contrast setting every chosen state and the state dots still show", () => {
  const block = forced();
  const marks = new Set<string>();
  for (const css of sheets) for (const m of css.matchAll(/\[aria-(pressed|current|selected)(="[a-z]+")?\]|\.is-selected\b/g)) marks.add(m[0]);
  const covered = (mark: string) => (mark === "[aria-current]" ? block.includes('[aria-current="page"]') : mark.endsWith('="false"]') || block.includes(mark));
  assert.deepEqual([...marks].filter((m) => !covered(m)), []);
  assert.match(block, /\[aria-pressed="true"\][^{]*\{[^}]*background: Highlight/);
  assert.match(block, /\.dot \{[^}]*forced-color-adjust: none/);
});

test("under a high-contrast setting lines picked for a comment, the ring on a chosen control and the editor's compared lines still show", () => {
  const block = forced();
  assert.match(block, /\.is-picked \{[^}]*background: Highlight/);
  // A chosen control keeps its own colours, its white ring among them, which a light contrast theme hides.
  assert.match(block, /:is\(\[aria-pressed="true"\][^)]*\.is-selected, \.is-picked\):focus-visible \{\s*outline-color: CanvasText !important/);
  assert.match(block, /\.cm-insertedLine,\s*\.cm-deletedLine \{\s*border-left: 3px solid Highlight/);
});

// Less motion: nothing in the stylesheets moves, and nothing scrolls smoothly, so there is nothing for the setting to turn off.
test("no stylesheet animates or scrolls smoothly, and no code asks for a smooth scroll", () => {
  const moving = sheets.filter((css) => /(^|[;{\s])(transition|animation)(-[a-z-]+)?\s*:|@keyframes|scroll-behavior:\s*smooth/m.test(css));
  assert.deepEqual(moving, []);
  const code = (readdirSync(src, { recursive: true }) as string[]).filter((f) => /\.tsx?$/.test(f)).filter((f) => /behavior:\s*"smooth"/.test(readFileSync(join(src, f), "utf8")));
  assert.deepEqual(code, []);
});

// 1280 wide at 200% zoom is 640: the toolbar's fixed minimums give way below 900.
test("in a small or zoomed window the toolbar's search field and names give way, so its end stays on screen", () => {
  const shell = readFileSync(join(src, "styles", "shell.css"), "utf8");
  const m = /@media \(max-width: (\d+)px\) \{([\s\S]*?)\n\}/.exec(shell);
  assert.ok(m && Number(m[1]) >= 640, "a rule for windows at least as small as 640");
  assert.match(m![2]!, /\.search-field \{[^}]*min-width: 0/);
  assert.match(m![2]!, /\.toolbar-pick \{[^}]*max-width: 14ch/);
});
