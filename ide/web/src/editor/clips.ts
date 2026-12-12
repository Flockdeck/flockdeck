// Paste from history: the texts last copied or cut in the editor, newest
// first. They are kept in this window's memory only, never stored, since
// copied text can hold a secret.
import { EditorSelection, type EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { asFile } from "./lsp/places.ts";
import { visible } from "../app/text.ts";

/** How many texts the history keeps. */
export const clipsKept = 20;

/** The texts copied or cut, newest first, each once. */
export class ClipHistory {
  #texts: string[] = [];

  add(text: string): void {
    if (!text) return;
    this.#texts = [text, ...this.#texts.filter((t) => t !== text)].slice(0, clipsKept);
  }

  list(): readonly string[] {
    return this.#texts;
  }
}

/** This window's history, which every editor in it shares. */
export const clips = new ClipHistory();

/**
 * The text a copy or cut takes, as the editor puts it on the clipboard: each
 * selection, or with none, each caret's whole line.
 */
export function copiedText(state: EditorState): string {
  const ranges = state.selection.ranges;
  if (ranges.some((r) => !r.empty)) {
    return ranges.filter((r) => !r.empty).map((r) => state.sliceDoc(r.from, r.to)).join(state.lineBreak);
  }
  const lines = [...new Set(ranges.map((r) => state.doc.lineAt(r.head).number))].map((n) => state.doc.line(n).text);
  return lines.map((l) => l + state.lineBreak).join("");
}

/** Keeps what each copy and cut in the editor takes. */
export const keepClips = (history = clips) =>
  EditorView.domEventHandlers({
    copy: (_, view) => void history.add(copiedText(view.state)),
    cut: (_, view) => void history.add(copiedText(view.state)),
  });

/** A text's label in the picker: its first line, cut short, with its line count if more. */
export function clipLabel(text: string, width = 60): string {
  const lines = text.split(/\r\n?|\n/);
  while (lines.length > 1 && lines.at(-1) === "") lines.pop();
  const first = visible(lines.find((l) => l.trim()) ?? lines[0] ?? "").trim();
  const short = first.length > width ? first.slice(0, width - 3) + "..." : first;
  return lines.length > 1 ? `${short} (${lines.length} lines)` : short;
}

/** Writes text over the selection, as a paste does, in the file's line endings. */
export function pasteText(view: EditorView, text: string): void {
  const insert = asFile(view.state, text);
  view.dispatch(
    view.state.changeByRange((r) => ({ changes: { from: r.from, to: r.to, insert }, range: EditorSelection.cursor(r.from + insert.length) })),
    { userEvent: "input.paste", scrollIntoView: true },
  );
}
