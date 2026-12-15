import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

// The tests run compiled from .test-out, with ide/web as the working directory.
const dir = join(process.cwd(), "src", "phone");
const sheets = (readdirSync(dir, { recursive: true }) as string[]).filter((f) => f.endsWith(".css")).map((f) => ({ f, css: readFileSync(join(dir, f), "utf8") }));

// A larger text setting makes the letters larger, not a line height or a
// width given in pixels: lines would then run into each other, and the
// status words beside the title, on a phone on its side, over the title.
test("on the phone line heights, and the title's room for the status words, grow with the text", () => {
  for (const { f, css } of sheets) assert.doesNotMatch(css, /line-height:\s*[\d.]+px/, f);
  const phone = sheets.find((s) => s.f.endsWith("phone.css"))!.css;
  const landscape = phone.slice(phone.indexOf("@media (orientation: landscape)"));
  assert.match(landscape, /\.phone-head \{[^}]*padding-right: calc\([\d.]+em/);
});
