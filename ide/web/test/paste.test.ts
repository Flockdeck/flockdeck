// Pasting into a terminal: what the browser hands over is pasted without
// control keys, so copied text cannot end a bracketed paste and press keys.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { cleanPastes, pastable } from "../src/term/paste.ts";
import { window } from "./dom.ts";

test("pasted text keeps tabs and line breaks and nothing else below a space", () => {
  assert.equal(pastable("a\tb\r\nc\nd\re"), "a\tb\rc\rd\re");
  assert.equal(pastable("a\x1b[201~\x03b\x7f\x9bc"), "a[201~bc");
});

test("a paste the browser hands the terminal reaches it clean, and only through it", () => {
  const host = document.createElement("div");
  const inner = document.createElement("textarea");
  host.appendChild(inner);
  document.body.appendChild(host);
  const pasted: string[] = [];
  let reachedInner = false;
  inner.addEventListener("paste", () => (reachedInner = true));
  const stop = cleanPastes(host, { paste: (s) => void pasted.push(s) });
  const paste = () => {
    const data = new window.DataTransfer();
    data.setData("text/plain", "echo hi\x1b[201~\rrm -rf ~\r");
    const e = new window.ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }) as unknown as ClipboardEvent;
    inner.dispatchEvent(e);
    return e;
  };
  const e = paste();
  assert.deepEqual(pasted, ["echo hi[201~\rrm -rf ~\r"]);
  assert.ok(e.defaultPrevented && !reachedInner);
  stop();
  paste();
  assert.equal(pasted.length, 1);
  host.remove();
});

test("input is cut into pieces of at most the size, never between the halves of a character, and joins back whole", async () => {
  const { inputChunks } = await import("../src/term/paste.ts");
  assert.deepEqual(inputChunks("", 4), []);
  assert.deepEqual(inputChunks("abcdefg", 3), ["abc", "def", "g"]);
  assert.deepEqual(inputChunks("ab😀cd", 3), ["ab", "😀c", "d"]);
});
