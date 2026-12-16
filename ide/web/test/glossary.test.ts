// The window calls each thing by one name, as src/app/glossary.md lists:
// the computer Flockdeck runs on is the machine, never the host or this computer.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import assert from "node:assert/strict";

const src = join(process.cwd(), "src");
// The fakes and the demo stand in for the host, and say so.
const skip = /(^|[\\/])(fake[a-z]*|demo)\.ts$/;
const files = (readdirSync(src, { recursive: true }) as string[]).filter((f) => /\.tsx?$/.test(f) && !skip.test(f));

/**
 * The text of a file's string literals and JSX text, comments left out, and
 * Settings' search aliases: words someone may type, as "host log", not words
 * the window says.
 */
function shownText(code: string): string[] {
  const bare = code.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "").replace(/^\s*aliases: .*$/gm, "");
  return [...bare.matchAll(/"([^"\n]*)"|`([^`]*)`|>([^<>{}\n]+)</g)].map((m) => m[1] ?? m[2] ?? m[3] ?? "");
}

test("no product text calls the machine the host or this computer", () => {
  const wrong = /\b(the host|the host's|on the host|Host log|this computer|the computer|Flockdeck host|Flockdeck's host)\b/i;
  const found = files.flatMap((f) => shownText(readFileSync(join(src, f), "utf8")).filter((t) => wrong.test(t)).map((t) => `${f}: ${t.trim().slice(0, 80)}`));
  // The host's own refusal, matched as it words it.
  assert.deepEqual(found.filter((x) => !x.includes("this can only be done on this computer")), []);
});

test("the glossary lists each word with the ones it replaces", () => {
  const glossary = readFileSync(join(src, "app", "glossary.md"), "utf8");
  for (const row of ["| The computer Flockdeck runs on | machine, or its name | host, computer, desktop |", "| A machine on your Flockdeck account, as remote access lists it | desktop (Desktops, This desktop) | computer |", "| Stopping a session for good | End | Stop, Close, Kill |", "| Doing a failed read or connection once more | Try again | Retry |", "| A device that may only look | Watch | viewer, read-only |", "| A session's briefing, and whether it may start helpers | role | agent type, persona |"]) assert.ok(glossary.includes(row), row);
});

test("no button says Retry: the glossary's word is Try again", () => {
  const wrong = /^\s*Retry(ing)?\b|\. Retrying\b/;
  // JSX text on a line of its own, which shownText does not take.
  const lines = (code: string) => code.split("\n").filter((l) => /^\s*Retry\s*$/.test(l));
  const found = files.flatMap((f) => {
    const code = readFileSync(join(src, f), "utf8");
    return [...shownText(code).filter((t) => wrong.test(t)), ...lines(code)].map((t) => `${f}: ${t.trim().slice(0, 80)}`);
  });
  assert.deepEqual(found, []);
});

test("no product text calls a Watch device a viewer or read-only, or a role an agent type", () => {
  const wrong = /\b(viewer|read-only device|agent type|persona)\b/i;
  const found = files.flatMap((f) => shownText(readFileSync(join(src, f), "utf8")).filter((t) => wrong.test(t) && !t.startsWith("./")).map((t) => `${f}: ${t.trim().slice(0, 80)}`));
  assert.deepEqual(found, []);
});
