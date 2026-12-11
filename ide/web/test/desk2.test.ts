// The second desk review: Go to line's key in the installed app, Esc back to
// the editor, F6 through the regions, recent notices, file paths in a
// terminal and Interrupt.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { window } from "./dom.ts";

after(() => window.happyDOM.close());

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("Ctrl+G, Cmd+L on a Mac, is Go to line in the installed app's window, and the browser's in a tab", () => {
  assert.deepEqual(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, true), { type: "goToLine" });
  assert.deepEqual(actionFor(key("KeyL", { metaKey: true }), "other", true, {}, true), { type: "goToLine" });
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, false), undefined, "find next, in a browser tab");
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "terminal", false, {}, true), undefined, "a terminal keeps Ctrl+G");
});
