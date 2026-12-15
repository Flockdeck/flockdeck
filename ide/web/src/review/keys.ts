// The keyboard in a diff, a branch's or one file's: next and previous change,
// as in the conflict editor, next and previous file, and, in a branch's diff,
// line by line between the line numbers, which start a comment. Each change is
// one Tab stop, not each line.

/** Where a key in the diff moves the focus. */
export interface DiffMove {
  to: "change" | "file" | "line";
  step: 1 | -1;
}

interface DiffKey {
  key: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

/** What a key pressed in the diff does, or undefined. onLine: the focus is on a line. */
export function diffMove(e: DiffKey, mac: boolean, onLine: boolean): DiffMove | undefined {
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  if (e.key === "F7" && mod && !e.altKey) return { to: "change", step: e.shiftKey ? -1 : 1 };
  if (e.ctrlKey || e.metaKey || e.shiftKey) return undefined;
  const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : undefined;
  if (!step) return undefined;
  if (e.altKey) return { to: "file", step };
  return onLine ? { to: "line", step } : undefined;
}

/** What a move between the changes or files of a diff says: where it landed, or that there is no more that way. */
export function placeText(to: "change" | "file", at: number, of: number, file: string): string {
  if (at < 1) return `This is the first ${to === "change" ? "change" : "changed file"}.`;
  if (at > of) return `This is the last ${to === "change" ? "change" : "changed file"}.`;
  return to === "change" ? `Change ${at} of ${of}, in ${file}.` : `File ${at} of ${of}: ${file}.`;
}

/** placeText for a move of step that landed on the target at index, or on none (-1): past the end it was going to. */
export function landedText(to: "change" | "file", index: number, step: 1 | -1, of: number, file: string): string {
  return placeText(to, index >= 0 ? index + 1 : step === 1 ? of + 1 : 0, of, file);
}

/** The keys, for the shortcuts list. */
export const diffKeys = (mac: boolean): [string, string][] => [
  [mac ? "Cmd+F7 / Cmd+Shift+F7" : "Ctrl+F7 / Ctrl+Shift+F7", "Next or previous change, in a diff"],
  ["Alt+Down / Alt+Up", "Next or previous file, in a diff"],
  ["Alt+Shift+Down / Alt+Shift+Up", "Next or previous comment, in a branch's diff"],
  ["Down / Up", "Next or previous line, from a line number in a branch's diff"],
];

/** Which of targets is step away from the one at or before the focus, in document order; undefined past either end. */
export function stepFrom<T>(targets: readonly T[], focusAt: (t: T) => "before" | "same" | "after", step: 1 | -1): T | undefined {
  // The last target at or before the focus, or -1 when the focus is above them all.
  let at = -1;
  let same = false;
  for (let i = 0; i < targets.length; i++) {
    const where = focusAt(targets[i]!);
    if (where === "after") break;
    at = i;
    same = where === "same";
  }
  const next = step === 1 ? at + 1 : same ? at - 1 : at;
  return targets[next];
}

/** Where el is against the focus, for stepFrom. */
export const focusAgainst = (el: Element): "before" | "same" | "after" => {
  const focus = document.activeElement;
  if (!focus || el.contains(focus)) return "same";
  return el.compareDocumentPosition(focus) & Node.DOCUMENT_POSITION_FOLLOWING ? "before" : "after";
};
