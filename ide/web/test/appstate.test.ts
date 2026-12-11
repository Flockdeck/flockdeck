// The window's state changes with every caret move, so a component that
// subscribes to all of it is drawn again on every keystroke, and so is
// everything under it. Components pick the keys they use with useAppPick.
// A file that truly needs the whole state goes in allowed, with the reason.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const allowed: Record<string, string> = {};

const src = new URL("../../../src/", import.meta.url);
const whole = /\buseAppState\b|useStore\(\s*(?:[\w.]+\.)?app\.store\s*\)|useStore\(\s*useApp\(\)\.store\s*\)/;

function sources(): string[] {
  return (readdirSync(src, { recursive: true }) as string[])
    .map((f) => f.replaceAll("\\", "/"))
    .filter((f) => /\.tsx?$/.test(f) && !f.endsWith(".d.ts"));
}

test("no component subscribes to the whole window state without a reason", () => {
  const found = sources().filter((f) => whole.test(readFileSync(new URL(f, src), "utf8")));
  const unexplained = found.filter((f) => !allowed[f]?.trim());
  assert.deepEqual(unexplained, [], "pick the keys with useAppPick, or add the file to allowed with a reason");
  const stale = Object.keys(allowed).filter((f) => !found.includes(f));
  assert.deepEqual(stale, [], "these allowed files no longer subscribe to the whole state");
});

test("the check finds a whole-state subscription", () => {
  for (const line of ["const s = useAppState();", "useStore(app.store);", "useStore(live.app.store)", "useStore(useApp().store)"]) assert.ok(whole.test(line), line);
  for (const line of ['useAppPick("conn")', "useStore(app.buffers.store)", "useSelect(app.store, (s) => s.conn)"]) assert.ok(!whole.test(line), line);
});
