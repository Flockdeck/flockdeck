// Pasting into a terminal. xterm.js brackets pasted text but passes control
// characters through, so copied text holding ESC[201~ would end the paste
// early and what followed would reach the program as keys.
import type { Terminal as Xterm } from "@xterm/xterm";
import { HostError } from "../net/transport.ts";

/**
 * Text as a paste carries it: each line break is Enter, and every other
 * control character but tab is dropped.
 */
export function pastable(text: string): string {
  return text.replace(/\r\n?|\n/g, "\r").replace(/[\x00-\x08\x0a-\x0c\x0e-\x1f\x7f-\x9f]/g, "");
}

/** A paste longer than this, in characters, is asked about first. */
export const pasteAsk = 100_000;

/** What a large paste holds, as the question about it says. */
export const pasteSize = (text: string): string =>
  `${text.length.toLocaleString("en")} characters on ${text.split(/\r\n?|\n/).length.toLocaleString("en")} lines`;

/**
 * The most of the input sent in one call, in characters: with JSON's
 * escapes, well under the largest message the host takes.
 */
export const inputChunk = 32 * 1024;

/** Input cut into pieces of at most size, never between the halves of a surrogate pair. */
export function inputChunks(data: string, size = inputChunk): string[] {
  const out: string[] = [];
  for (let at = 0; at < data.length; ) {
    let end = Math.min(at + size, data.length);
    if (end < data.length && /[\uD800-\uDBFF]/.test(data[end - 1]!)) end--;
    out.push(data.slice(at, end));
    at = end;
  }
  return out;
}

/** How often a piece the host refused as too much is sent again, and for how long. */
export const inputRetry = { every: 100, for: 30_000 };

/**
 * A terminal's sender of input. Input of one piece goes at once, as typing
 * does. Larger input goes a piece at a time, each once the host has taken the
 * one before, and input after it waits behind it. The host holds at most
 * 1 MB that the program has not read and refuses more: pieces sent all at
 * once could be refused in the middle and taken again after, and the program
 * would read the paste with a hole in it. A piece refused as too much is sent
 * again once the program may have read some; any other refusal drops what is
 * left, so that nothing reaches the program out of its place.
 */
export function inputSender(
  send: (data: string) => Promise<unknown>,
  fail: (e: unknown) => void,
  wait = (ms: number) => new Promise<void>((r) => setTimeout(r, ms)),
): (data: string) => void {
  const queue: string[] = [];
  let sending = false;
  const taken = async (part: string) => {
    for (const until = Date.now() + inputRetry.for; ; ) {
      try {
        return await send(part);
      } catch (e) {
        if (!(e instanceof HostError && e.code === "too_large") || Date.now() >= until) throw e;
        await wait(inputRetry.every);
      }
    }
  };
  const run = async () => {
    sending = true;
    while (queue.length > 0) {
      try {
        await taken(queue[0]!);
        queue.shift();
      } catch (e) {
        queue.length = 0;
        fail(e);
      }
    }
    sending = false;
  };
  return (data) => {
    const parts = inputChunks(data);
    if (!sending && parts.length <= 1) {
      send(data).catch(fail);
      return;
    }
    queue.push(...parts);
    if (!sending) void run();
  };
}

/**
 * Takes the pastes the browser hands the terminal in host, and pastes them
 * clean. One longer than pasteAsk goes only once ask calls paste.
 */
export function cleanPastes(host: HTMLElement, term: Pick<Xterm, "paste">, ask?: (size: string, paste: () => void) => void): () => void {
  const onPaste = (e: ClipboardEvent) => {
    const text = e.clipboardData?.getData("text/plain");
    if (text === undefined) return;
    // Before xterm.js, which listens inside host.
    e.preventDefault();
    e.stopPropagation();
    const paste = () => term.paste(pastable(text));
    if (ask && text.length > pasteAsk) ask(pasteSize(text), paste);
    else paste();
  };
  host.addEventListener("paste", onPaste, true);
  return () => host.removeEventListener("paste", onPaste, true);
}
