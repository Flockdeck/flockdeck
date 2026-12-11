// Text commands from JetBrains editors: Join lines and Toggle case. Each acts
// on every caret and selection, and one undo takes it back.
import { EditorSelection, type EditorState, type SelectionRange } from "@codemirror/state";
import type { Command } from "@codemirror/view";

/** Line comment token of the language at pos, such as "//", if it has one. */
function lineComment(state: EditorState, pos: number): string | undefined {
  const tokens = state.languageDataAt<{ line?: string }>("commentTokens", pos)[0];
  return tokens?.line;
}

/**
 * The text that joins two lines: nothing after an opening bracket or before a
 * closing one, a dot, a comma or a semicolon, and one space anywhere else.
 */
export function joiner(left: string, right: string): string {
  if (left === "" || right === "") return "";
  if (/[([{]$/.test(left) || /^[)\]}.,;]/.test(right)) return "";
  return " ";
}

/**
 * Joins the line at line number n with the next: the line break goes, with the
 * spaces at the end of the first and the start of the second, and so does the
 * second's comment token when both lines are comments of the same kind.
 * Returns the change and where the two now meet.
 */
function joinAt(state: EditorState, n: number): { from: number; to: number; insert: string; at: number } {
  const line = state.doc.line(n);
  const next = state.doc.line(n + 1);
  const left = line.text.replace(/\s+$/, "");
  let right = next.text.replace(/^\s+/, "");
  const token = lineComment(state, line.from);
  if (token && left.trimStart().startsWith(token) && right.startsWith(token)) right = right.slice(token.length).replace(/^\s+/, "");
  const from = line.from + left.length;
  const to = next.to - right.length;
  const insert = joiner(left, right);
  return { from, to, insert, at: from + insert.length };
}

/**
 * Join lines (Ctrl+Shift+J): a caret's line takes the next one onto its end,
 * and a selection's lines become one. The caret goes where the last two lines
 * met.
 */
export const joinLines: Command = (view) => {
  const { state } = view;
  if (state.readOnly) return false;
  const tr = state.changeByRange((r: SelectionRange) => {
    const first = state.doc.lineAt(r.from).number;
    let last = state.doc.lineAt(r.to).number;
    // A selection that ends at the start of a line leaves that line be.
    if (!r.empty && last > first && state.doc.line(last).from === r.to) last--;
    if (last === first) last = first + 1;
    if (last > state.doc.lines) return { range: r };
    const changes = [];
    let at = r.head;
    for (let n = first; n < last; n++) {
      const c = joinAt(state, n);
      changes.push({ from: c.from, to: c.to, insert: c.insert });
      at = c.at;
    }
    const set = state.changes(changes);
    return { changes: set, range: EditorSelection.cursor(set.mapPos(at, 1)) };
  });
  view.dispatch(state.update(tr, { scrollIntoView: true, userEvent: "input.join" }));
  return true;
};

/** text in upper case, or in lower case if it has no lower-case letter. */
export const toggledCase = (text: string): string => (text.toUpperCase() === text ? text.toLowerCase() : text.toUpperCase());

/**
 * Toggle case (Ctrl+Shift+U): the selection in upper case, or in lower case if
 * it is all upper case already. A caret with no selection takes the word it
 * is in, and the word stays selected, so a second press toggles it back.
 */
export const toggleCase: Command = (view) => {
  const { state } = view;
  if (state.readOnly) return false;
  const tr = state.changeByRange((r: SelectionRange) => {
    const range = r.empty ? state.wordAt(r.head) : r;
    if (!range || range.empty) return { range: r };
    const text = state.sliceDoc(range.from, range.to);
    const insert = toggledCase(text);
    return {
      changes: { from: range.from, to: range.to, insert },
      range: EditorSelection.range(range.from, range.from + insert.length),
    };
  });
  view.dispatch(state.update(tr, { userEvent: "input.case" }));
  return true;
};
