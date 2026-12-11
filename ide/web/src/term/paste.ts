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

/** Takes the pastes the browser hands the terminal in host, and pastes them clean. */
export function cleanPastes(host: HTMLElement, term: Pick<Xterm, "paste">): () => void {
  const onPaste = (e: ClipboardEvent) => {
    const text = e.clipboardData?.getData("text/plain");
    if (text === undefined) return;
    // Before xterm.js, which listens inside host.
    e.preventDefault();
    e.stopPropagation();
    term.paste(pastable(text));
  };
  host.addEventListener("paste", onPaste, true);
  return () => host.removeEventListener("paste", onPaste, true);
}
