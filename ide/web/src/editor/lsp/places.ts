// Places in the editor as language servers name them.
import { StateField, type EditorState, type Text, type Transaction } from "@codemirror/state";
import type { LSPPosition } from "../../../../proto/ts/proto.ts";

/*
 * Language servers, git and the host's search end a line at every \r\n, \r
 * and \n. The editor splits a file only at its own line ending, so in a file
 * that mixes them a stray one stays inside its line, and every line after it
 * would be one off. Such a text has its lines counted again, once.
 */

interface Lines {
  starts: number[];
  ends: number[];
}

const counted = new WeakMap<Text, Lines | null>();

function strayLines(doc: Text): Lines | null {
  const held = counted.get(doc);
  if (held !== undefined) return held;
  let found: Lines | null = null;
  let at = 0;
  let n = 0;
  const breaks = /\r\n|\r|\n/g;
  for (const text of doc.iterLines()) {
    if (/[\r\n]/.test(text)) {
      if (!found) {
        // The lines before this one are plain.
        found = { starts: [], ends: [] };
        for (let i = 1; i <= n; i++) {
          const line = doc.line(i);
          found.starts.push(line.from);
          found.ends.push(line.to);
        }
      }
      breaks.lastIndex = 0;
      let start = 0;
      for (let m = breaks.exec(text); m; m = breaks.exec(text)) {
        found.starts.push(at + start);
        found.ends.push(at + m.index);
        start = m.index + m[0].length;
      }
      found.starts.push(at + start);
      found.ends.push(at + text.length);
    } else if (found) {
      found.starts.push(at);
      found.ends.push(at + text.length);
    }
    at += text.length + 1;
    n++;
  }
  counted.set(doc, found);
  return found;
}

/**
 * Says of an edit's new text that it has no stray line ending, without
 * reading it, when the text before had none and nothing inserted has one.
 * Reading every line again at each keystroke slowed typing in a long file.
 */
export function carryPlain(tr: Pick<Transaction, "docChanged" | "startState" | "changes" | "newDoc">): void {
  if (!tr.docChanged || counted.get(tr.startState.doc) !== null || counted.has(tr.newDoc)) return;
  let stray = false;
  tr.changes.iterChanges((_fa, _ta, _fb, _tb, inserted) => {
    if (stray) return;
    for (const text of inserted.iterLines()) if (/[\r\n]/.test(text)) stray = true;
  });
  if (!stray) counted.set(tr.newDoc, null);
}

/** Keeps the count of a plain text's lines with each edit. */
export const keepLineCounts = StateField.define<null>({
  create: () => null,
  update: (v, tr) => (carryPlain(tr), v),
});

/** A place in the editor as a language server names it. */
export function posAt(doc: Text, offset: number): LSPPosition {
  const lines = strayLines(doc);
  if (!lines) {
    const line = doc.lineAt(offset);
    return { line: line.number - 1, character: offset - line.from };
  }
  let lo = 0;
  let hi = lines.starts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (lines.starts[mid]! <= offset) lo = mid;
    else hi = mid - 1;
  }
  return { line: lo, character: Math.min(offset, lines.ends[lo]!) - lines.starts[lo]! };
}

/** The editor's place for a language server's, kept within its line. */
export function offsetIn(doc: Text, p: LSPPosition): number {
  const lines = strayLines(doc);
  if (!lines) {
    if (p.line >= doc.lines) return doc.length;
    const line = doc.line(p.line + 1);
    return Math.min(line.from + p.character, line.to);
  }
  if (p.line >= lines.starts.length) return doc.length;
  return Math.min(lines.starts[p.line]! + p.character, lines.ends[p.line]!);
}

/** Text from outside, with its lines ended as the file ends them. */
export const asFile = (state: EditorState, text: string) => text.replace(/\r\n?|\n/g, state.lineBreak);
