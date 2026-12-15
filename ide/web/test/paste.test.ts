// Pasting into a terminal: what the browser hands over is pasted without
// control keys, so copied text cannot end a bracketed paste and press keys.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { cleanPastes, inputSender, pastable } from "../src/term/paste.ts";
import { HostError } from "../src/net/transport.ts";
import { settled } from "./dom.ts";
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

/** A host's term.input: what it took, in order, refusing as too much while full says so. */
function inputHost(full: (call: number) => boolean, refuse?: (call: number) => HostError | undefined) {
  const took: string[] = [];
  let calls = 0;
  const send = async (data: string) => {
    const call = calls++;
    await Promise.resolve();
    const no = refuse?.(call);
    if (no) throw no;
    if (full(call)) throw new HostError("too_large", "the shell has stopped accepting input");
    took.push(data);
  };
  return { took, send, calls: () => calls };
}

const pieces = ["a".repeat(32 * 1024), "b".repeat(32 * 1024), "c".repeat(32 * 1024), "d"].join("");

test("a large paste the host is too full to take in the middle goes in whole once it can, with no hole", async () => {
  // The program reads slowly: the second and third tries find the host full.
  const host = inputHost((call) => call === 1 || call === 2);
  const failed: unknown[] = [];
  const input = inputSender(host.send, (e) => failed.push(e), async () => {});
  await settled(() => input(pieces));
  await settled();
  assert.deepEqual(failed, []);
  assert.equal(host.took.join(""), pieces, "whole and in order");
});

test("any other refusal of a paste's piece sends none of the rest, and says so once", async () => {
  const host = inputHost(() => false, (call) => (call === 1 ? new HostError("not_found", "that terminal is closed") : undefined));
  const failed: unknown[] = [];
  const input = inputSender(host.send, (e) => failed.push(e), async () => {});
  await settled(() => input(pieces));
  await settled();
  assert.equal(failed.length, 1);
  assert.equal(host.took.join(""), "a".repeat(32 * 1024), "the first piece only: nothing after the gap");
  assert.equal(host.calls(), 2);
});

test("typing goes at once, and typing during a large paste goes after it", async () => {
  const sent: string[] = [];
  const answers: (() => void)[] = [];
  const input = inputSender((data) => (sent.push(data), new Promise<void>((r) => answers.push(r))), () => {}, async () => {});
  input("l");
  input("s");
  assert.deepEqual(sent, ["l", "s"], "each key without waiting for the one before");
  input(pieces);
  input("x");
  assert.equal(sent.length, 3, "a paste's pieces go one at a time");
  for (let i = 0; i < 6 && answers.length > 0; i++) await settled(() => answers.shift()!());
  while (answers.length > 0) await settled(() => answers.shift()!());
  assert.equal(sent.slice(2).join(""), pieces + "x");
});
