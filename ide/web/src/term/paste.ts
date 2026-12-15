// Pasting into a terminal. xterm.js brackets pasted text but passes control
// characters through, so copied text holding ESC[201~ would end the paste
// early and what followed would reach the program as keys.
import type { Terminal as Xterm } from "@xterm/xterm";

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
