// A failure the host reports is shown through errorText, which words a fault
// with what to do and where the log has it, and a Watch device's refusal with
// the device it needs. Its message as it came is a log line.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";

const src = join(process.cwd(), "src");

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    return statSync(p).isDirectory() ? files(p) : /\.tsx?$/.test(name) ? [p] : [];
  });
}

// A caught error's message read as it came.
const raw = /\((?:e|err) as (?:Host)?Error\)\.message|\((?:e|err): Error\) =>/;

// Where an error is the window's own, or its message is matched or known.
const allowed = new Set([
  "pair/emailpair.ts", // the browser's own refusals, worded here
  "pair/pairing.ts",
]);

test("no error from the host is shown as its message came", () => {
  const found: string[] = [];
  for (const p of files(src)) {
    const name = relative(src, p).replaceAll("\\", "/");
    if (name.startsWith("net/") || allowed.has(name)) continue;
    readFileSync(p, "utf8")
      .split("\n")
      .forEach((line, i) => raw.test(line) && found.push(`${name}:${i + 1}: ${line.trim()}`));
  }
  assert.deepEqual(found, [], "show these with errorText(e, app.machine)");
});
