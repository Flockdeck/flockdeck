// Folding by what the language server says, where it says anything. The
// syntax folds the rest.
import { RangeSet, RangeValue, StateEffect, StateField, type EditorState, type Extension } from "@codemirror/state";
import { ViewPlugin, type EditorView } from "@codemirror/view";
import { foldService } from "@codemirror/language";
import type { LSPFold } from "../../../../proto/ts/proto.ts";
import { offsetIn } from "./places.ts";

class Stretch extends RangeValue {}
const stretch = new Stretch();

/** The server's folds for the text as it is now. */
export const setServerFolds = StateEffect.define<LSPFold[]>();

const serverFolds = StateField.define<RangeSet<Stretch>>({
  create: () => RangeSet.empty,
  update(held, tr) {
    for (const e of tr.effects) if (e.is(setServerFolds)) return stretches(tr.state, e.value);
    return tr.docChanged ? held.map(tr.changes) : held;
  },
});

/** From the end of the first line to the end of the last, which a fold hides. */
function stretches(state: EditorState, folds: LSPFold[]): RangeSet<Stretch> {
  const doc = state.doc;
  const ranges = folds
    .map((f) => ({ from: doc.lineAt(offsetIn(doc, { line: f.startLine, character: 0 })).to, to: doc.lineAt(offsetIn(doc, { line: f.endLine, character: 0 })).to }))
    .filter((r) => r.to > r.from)
    .map((r) => stretch.range(r.from, r.to));
  return RangeSet.of(ranges, true);
}

/** The longest of the server's folds that starts at the end of a line. */
function serverFold(state: EditorState, _lineStart: number, lineEnd: number): { from: number; to: number } | null {
  let found: { from: number; to: number } | null = null;
  state.field(serverFolds, false)?.between(lineEnd, lineEnd, (from, to) => {
    if (from === lineEnd && (!found || to > found.to)) found = { from, to };
  });
  return found;
}

/**
 * Asks for the folds when the editor opens and after typing stops for a
 * while. An answer for a text that has changed since is dropped.
 */
export function serverFolding(ask: () => Promise<LSPFold[] | undefined> | undefined, delay = 800): Extension {
  return [
    serverFolds,
    foldService.of(serverFold),
    ViewPlugin.define((view: EditorView) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      let gone = false;
      const fetch = () => {
        const doc = view.state.doc;
        void ask()?.then((folds) => {
          if (folds && !gone && view.state.doc === doc) view.dispatch({ effects: setServerFolds.of(folds) });
        });
      };
      const later = () => {
        clearTimeout(timer);
        timer = setTimeout(fetch, delay);
      };
      later();
      return {
        update: (u) => void (u.docChanged && later()),
        destroy: () => {
          gone = true;
          clearTimeout(timer);
        },
      };
    }),
  ];
}
