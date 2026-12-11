// Surround with: templates that take the selection, as JetBrains editors
// have them. A body is a live template's, with $SELECTION$ where the
// selected text goes and \t for one indent.
import type { EditorState } from "@codemirror/state";
import type { EditorView } from "@codemirror/view";
import { snippet } from "@codemirror/autocomplete";
import { languageOf } from "./model.ts";

export interface SurroundTemplate {
  label: string;
  /** The template's language, as languageOf names it; none is every file's. */
  language?: string;
  body: string;
  /** Whether it takes whole lines, as a statement does, rather than the text selected. */
  lines?: boolean;
}

const selection = "$SELECTION$";

/** The editor's surround templates, a language's own first. */
export const surroundTemplates: readonly SurroundTemplate[] = [
  { label: "if", language: "go", body: "if ${1:cond} {\n\t$SELECTION$\n}${}", lines: true },
  { label: "for", language: "go", body: "for ${1:i}, ${2:v} := range ${3:list} {\n\t$SELECTION$\n}${}", lines: true },
  { label: "{ }", language: "go", body: "{\n\t$SELECTION$\n}${}", lines: true },
  { label: "if", language: "typescript", body: "if (${1:cond}) {\n\t$SELECTION$\n}${}", lines: true },
  { label: "for", language: "typescript", body: "for (const ${1:item} of ${2:list}) {\n\t$SELECTION$\n}${}", lines: true },
  { label: "try / catch", language: "typescript", body: "try {\n\t$SELECTION$\n} catch (${1:e}) {\n\t${}\n}", lines: true },
  { label: "{ }", language: "typescript", body: "{\n\t$SELECTION$\n}${}", lines: true },
  { label: "if", language: "python", body: "if ${1:cond}:\n\t$SELECTION$${}", lines: true },
  { label: "for", language: "python", body: "for ${1:item} in ${2:items}:\n\t$SELECTION$${}", lines: true },
  { label: "try / except", language: "python", body: "try:\n\t$SELECTION$\nexcept ${1:Exception}:\n\t${}", lines: true },
  { label: "with", language: "python", body: "with ${1:open(path)} as ${2:f}:\n\t$SELECTION$${}", lines: true },
  { label: "( )", body: "($SELECTION$)${}" },
  { label: "[ ]", body: "[$SELECTION$]${}" },
  { label: '" "', body: '"$SELECTION$"${}' },
  { label: "' '", body: "'$SELECTION$'${}" },
  { label: "` `", body: "`$SELECTION$`${}" },
];

/** The templates for a file: its language's, then every file's. */
export const surroundFor = (path: string) => {
  const language = languageOf(path);
  return surroundTemplates.filter((t) => !t.language || t.language === language);
};

// Braces in the selected text are text, not a template's fields.
const literal = (text: string) => text.replace(/[{}]/g, (b) => "\\" + b);

/**
 * Where a template goes and what it writes. A template of whole lines takes
 * the lines the selection touches, or the caret's line, from the first line's
 * text after its indent, which the lines keep; the others take the text
 * selected.
 */
export function surrounding(state: EditorState, t: SurroundTemplate): { from: number; to: number; body: string } {
  const sel = state.selection.main;
  if (!t.lines && !sel.empty) return { from: sel.from, to: sel.to, body: t.body.replace(selection, literal(state.sliceDoc(sel.from, sel.to))) };
  const first = state.doc.lineAt(sel.from);
  let last = state.doc.lineAt(sel.to);
  if (!sel.empty && last.number > first.number && sel.to === last.from) last = state.doc.line(last.number - 1);
  const indent = /^\s*/.exec(first.text)![0];
  const from = first.from + indent.length;
  if (!t.lines) return { from, to: first.to, body: t.body.replace(selection, literal(first.text.slice(indent.length))) };
  const lines = state.sliceDoc(from, last.to).split(state.lineBreak);
  const inner = lines.map((l, i) => (i === 0 ? l : l.startsWith(indent) ? l.slice(indent.length) : l.trimStart()));
  // Each line after the first is one indent further in, as the template's \t is.
  const body = t.body.replace(/^(.*)\$SELECTION\$/m, (_, before: string) => before + inner.map(literal).join("\n" + before.replace(/\S.*/, "")));
  return { from, to: last.to, body };
}

/** Writes the template round the selection, with its fields to fill in. */
export function surround(view: EditorView, t: SurroundTemplate): void {
  const { from, to, body } = surrounding(view.state, t);
  snippet(body)(view, { label: t.label }, from, to);
}
