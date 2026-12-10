// The annotate gutter: the commit that last changed each line. A line edited
// since the blame was read shows as not committed.
import { StateEffect, StateField, type ChangeDesc, type Text } from "@codemirror/state";
import { EditorView, GutterMarker, gutter } from "@codemirror/view";
import { diff } from "@codemirror/merge";
import type { BlameResult, CommitInfo } from "../../../proto/ts/proto.ts";
import { whenText } from "../history/model.ts";

/** For each line, the index of its commit, or null when it is not committed. */
export type LineCommits = readonly (number | null)[];

export interface Blame {
  commits: readonly CommitInfo[];
  lines: LineCommits;
}

/** The lines of a blame as read: what lies past its ranges is not committed. */
export function blameLines(r: BlameResult, count: number): LineCommits {
  const lines: (number | null)[] = new Array(count).fill(null);
  for (const range of r.ranges) {
    for (let i = 0; i < range.count; i++) {
      const at = range.line - 1 + i;
      if (at >= 0 && at < count) lines[at] = range.commit < 0 ? null : range.commit;
    }
  }
  return lines;
}

/**
 * The lines after changes from before to after. A line a change touched is not
 * committed; a whole line added or deleted moves the rest and leaves them be.
 */
export function mapLines(lines: LineCommits, changes: ChangeDesc, before: Text, after: Text): LineCommits {
  const out: (number | null)[] = [];
  let next = 1; // the first line of before not yet copied
  changes.iterChangedRanges((fromA, toA, fromB, toB) => {
    const a1 = before.lineAt(fromA).number;
    const b1 = after.lineAt(fromB).number;
    // Changes that start and end at line starts take whole lines.
    const whole = fromA === before.lineAt(fromA).from && toA === before.lineAt(toA).from && toB === after.lineAt(toB).from;
    const a2 = before.lineAt(toA).number - (whole ? 1 : 0);
    const b2 = after.lineAt(toB).number - (whole ? 1 : 0);
    for (; next < a1; next++) out.push(lines[next - 1] ?? null);
    for (let i = b1; i <= b2; i++) out.push(null);
    next = Math.max(next, a2 + 1);
  });
  for (; next <= before.lines; next++) out.push(lines[next - 1] ?? null);
  return out;
}

/**
 * The changes from lines a to lines b, in whole lines: each distinct line is
 * one character, so that the diff cannot cut a line in two. Undefined past the
 * characters there are to use.
 */
function lineDiff(a: readonly string[], b: readonly string[]) {
  const ids = new Map<string, string>();
  const code = (line: string) => {
    let c = ids.get(line);
    if (c === undefined) {
      const n = 0x100 + ids.size;
      // Past the surrogates, which come in pairs.
      c = String.fromCharCode(n < 0xd800 ? n : n + 0x800);
      ids.set(line, c);
    }
    return c;
  };
  if (new Set([...a, ...b]).size > 0xff00 - 0x900) return undefined;
  return diff(a.map(code).join(""), b.map(code).join(""));
}

/** A blame of text, carried on to doc, which is text with unsaved edits. */
export function blameOf(r: BlameResult, text: string, doc: Text): Blame {
  const was = text.split(/\r\n?|\n/);
  const lines = blameLines(r, was.length);
  const now = doc.toJSON();
  const changes = lineDiff(was, now);
  if (!changes) return { commits: r.commits, lines: now.map(() => null) };
  const out: (number | null)[] = [];
  let next = 0;
  for (const c of changes) {
    for (; next < c.fromA; next++) out.push(lines[next] ?? null);
    for (let i = c.fromB; i < c.toB; i++) out.push(null);
    next = c.toA;
  }
  for (; next < was.length; next++) out.push(lines[next] ?? null);
  return { commits: r.commits, lines: out };
}

export const setBlame = StateEffect.define<Blame | null>();

export const blameField = StateField.define<Blame | null>({
  create: () => null,
  update(blame, tr) {
    for (const e of tr.effects) if (e.is(setBlame)) return e.value;
    if (!blame || !tr.docChanged) return blame;
    return { commits: blame.commits, lines: mapLines(blame.lines, tr.changes, tr.startState.doc, tr.state.doc) };
  },
});

class Annotation extends GutterMarker {
  constructor(
    readonly text: string,
    readonly title: string,
    readonly committed: boolean,
  ) {
    super();
  }
  override eq(other: Annotation) {
    return other.text === this.text && other.title === this.title && other.committed === this.committed;
  }
  override toDOM() {
    const el = document.createElement("span");
    el.textContent = this.text;
    el.title = this.title;
    if (!this.committed) el.className = "cm-blame-none";
    return el;
  }
}

/** The commit of a line of the editor, numbered from 1. */
export function commitAt(blame: Blame | null, line: number): CommitInfo | undefined {
  const i = blame?.lines[line - 1];
  return i === null || i === undefined ? undefined : blame!.commits[i];
}

/** What the gutter says beside a line: something only where its commit changes. */
export function annotation(blame: Blame, line: number): { text: string; title: string; committed: boolean } | undefined {
  const here = blame.lines[line - 1];
  if (line > 1 && blame.lines[line - 2] === here) return undefined;
  const c = commitAt(blame, line);
  if (!c) return { text: "Not committed", title: "Not committed", committed: false };
  return { text: `${whenText(c.date)} ${c.author}`, title: `${c.subject}\n${c.author}, ${c.id.slice(0, 8)}`, committed: true };
}

/** The gutter, which shows blameField. open is given the commit of a line that is clicked. */
export function blameGutter(open: (c: CommitInfo) => void) {
  return [
    gutter({
      class: "cm-blame",
      lineMarker(view, block) {
        const blame = view.state.field(blameField);
        if (!blame) return null;
        const a = annotation(blame, view.state.doc.lineAt(block.from).number);
        return a ? new Annotation(a.text, a.title, a.committed) : null;
      },
      lineMarkerChange: (u) => u.startState.field(blameField) !== u.state.field(blameField),
      domEventHandlers: {
        click(view, block) {
          const c = commitAt(view.state.field(blameField), view.state.doc.lineAt(block.from).number);
          if (!c) return false;
          open(c);
          return true;
        },
      },
    }),
    EditorView.theme({
      ".cm-blame": { width: "22ch", cursor: "pointer" },
      ".cm-blame .cm-gutterElement": { overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", paddingRight: "1ch" },
      ".cm-blame-none": { opacity: "0.6" },
    }),
  ];
}
