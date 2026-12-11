// Tab after a template's abbreviation writes the template, in the editor.
import { Prec, type Extension } from "@codemirror/state";
import { keymap, type EditorView } from "@codemirror/view";
import { snippet } from "@codemirror/autocomplete";
import type { LiveTemplate } from "../../../proto/ts/proto.ts";
import { templateFor } from "./model.ts";

/** Writes the template whose abbreviation is just before the caret; false when there is none, for Tab to indent. */
export function expandTemplate(view: EditorView, path: string, mine: readonly LiveTemplate[]): boolean {
  const { state } = view;
  const sel = state.selection.main;
  if (state.readOnly || !sel.empty || state.selection.ranges.length > 1) return false;
  const line = state.doc.lineAt(sel.head);
  const word = /[A-Za-z_][A-Za-z0-9_]*$/.exec(line.text.slice(0, sel.head - line.from));
  // Only a whole word: a template is not written after a dot or inside a name.
  if (!word || /[\w.$]/.test(line.text.slice(0, sel.head - line.from - word[0].length).slice(-1))) return false;
  const t = templateFor(word[0], path, mine);
  if (!t) return false;
  snippet(t.body)(view, { label: t.abbr }, sel.head - word[0].length, sel.head);
  return true;
}

/** Tab expands templates, before it indents. The file and the person's templates are looked up late. */
export const liveTemplates = (get: () => { path: string; mine: readonly LiveTemplate[] } | undefined): Extension =>
  Prec.high(
    keymap.of([
      {
        key: "Tab",
        run: (view) => {
          const g = get();
          return !!g && expandTemplate(view, g.path, g.mine);
        },
      },
    ]),
  );
