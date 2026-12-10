// Errors, hover, definition, usages and quick fixes in the editor.
import { StateEffect, StateField, type EditorState, type Extension, type Range, type Text } from "@codemirror/state";
import { Decoration, EditorView, WidgetType, hoverTooltip, keymap, showTooltip, closeHoverTooltips, type DecorationSet, type Tooltip } from "@codemirror/view";
import { syntaxTree } from "@codemirror/language";
import { autocompletion, type Completion, type CompletionContext, type CompletionResult } from "@codemirror/autocomplete";
import type { LSPAction, LSPCompletion, LSPDiagnostic, LSPPosition } from "../../../../proto/ts/proto.ts";
import { arrowFocus } from "../../app/arrows.ts";
import { comboLabel } from "../../settings/model.ts";
import { isMac } from "../../app/ctx.ts";

/** What the editor asks of the window. */
export interface Intelligence {
  /** What is known about a place, or undefined for nothing. */
  hover(at: LSPPosition): Promise<{ text: string; source?: string } | undefined>;
  definition(at: LSPPosition, word: string): void;
  usages(at: LSPPosition, word: string): void;
  /** Asks for a new name for what is at a place, and renames it. */
  rename(at: LSPPosition, word: string): void;
  symbols(): void;
  /** What can be written at a place, or undefined for nothing. */
  complete(at: LSPPosition): Promise<LSPCompletion | undefined>;
  actions(from: LSPPosition, to: LSPPosition): Promise<LSPAction[]>;
  apply(action: LSPAction): void;
}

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

/* Errors */

export const setDiagnostics = StateEffect.define<LSPDiagnostic[]>();

class Under extends WidgetType {
  message: string;
  bad: boolean;
  constructor(message: string, bad: boolean) {
    super();
    this.message = message;
    this.bad = bad;
  }
  override eq(o: Under): boolean {
    return o.message === this.message && o.bad === this.bad;
  }
  toDOM(): HTMLElement {
    const box = document.createElement("div");
    box.className = this.bad ? "lsp-line is-error" : "lsp-line";
    const text = box.appendChild(document.createElement("span"));
    text.textContent = this.message.split("\n")[0]! + " ";
    box.appendChild(document.createElement("b")).textContent = comboLabel("Alt+Enter", isMac());
    box.appendChild(document.createTextNode(" for quick fixes"));
    return box;
  }
}

function decorate(state: EditorState, list: LSPDiagnostic[]): DecorationSet {
  const out: Range<Decoration>[] = [];
  const lines = new Map<number, LSPDiagnostic>();
  for (const d of list) {
    if (d.severity > 2) continue;
    let from = offsetIn(state.doc, d.range.start);
    let to = offsetIn(state.doc, d.range.end);
    if (to <= from) {
      // Something to underline, even at the end of a line.
      const line = state.doc.lineAt(from);
      if (from >= line.to) from = Math.max(line.from, line.to - 1);
      to = Math.min(line.to, from + 1);
    }
    if (to > from) out.push(Decoration.mark({ class: d.severity === 1 ? "lsp-error" : "lsp-warning", attributes: { title: d.message } }).range(from, to));
    const n = state.doc.lineAt(from).number;
    const held = lines.get(n);
    if (!held || d.severity < held.severity) lines.set(n, d);
  }
  for (const [n, d] of lines) {
    out.push(Decoration.widget({ widget: new Under(d.message, d.severity === 1), block: true, side: 1 }).range(state.doc.line(n).to));
  }
  return Decoration.set(out, true);
}

const diagnostics = StateField.define<{ list: LSPDiagnostic[]; marks: DecorationSet }>({
  create: () => ({ list: [], marks: Decoration.none }),
  update(held, tr) {
    for (const e of tr.effects) if (e.is(setDiagnostics)) return { list: e.value, marks: decorate(tr.state, e.value) };
    // Moved with the text until the server says again.
    return tr.docChanged ? { list: held.list, marks: held.marks.map(tr.changes) } : held;
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.marks),
});

/* Quick fixes */

const setFixes = StateEffect.define<Tooltip | null>();

const fixes = StateField.define<Tooltip | null>({
  create: () => null,
  update(held, tr) {
    for (const e of tr.effects) if (e.is(setFixes)) return e.value;
    return tr.docChanged || tr.selection ? null : held;
  },
  provide: (f) => showTooltip.from(f),
});

function fixMenu(pos: number, list: LSPAction[], on: Intelligence): Tooltip {
  return {
    pos,
    create(view) {
      const dom = document.createElement("div");
      dom.className = "lsp-fixes";
      dom.setAttribute("role", "menu");
      const shut = () => {
        view.dispatch({ effects: setFixes.of(null) });
        view.focus();
      };
      if (list.length === 0) dom.textContent = "No quick fixes here";
      for (const action of list) {
        const b = dom.appendChild(document.createElement("button"));
        b.type = "button";
        b.className = "row menu-item";
        b.setAttribute("role", "menuitem");
        b.textContent = action.title;
        b.onclick = () => {
          shut();
          on.apply(action);
        };
      }
      dom.onkeydown = (e) => {
        const items = [...dom.querySelectorAll("button")];
        if (e.key === "ArrowDown" || e.key === "ArrowUp") arrowFocus(e.key, items, document.activeElement, true);
        else if (e.key === "Escape" || e.key === "Tab") shut();
        else return;
        e.preventDefault();
        e.stopPropagation();
      };
      return { dom, mount: () => dom.querySelector("button")?.focus() };
    },
  };
}

/* Hover */

/** The server's markdown without the marks, which are not drawn. */
export const plain = (markdown: string) =>
  markdown
    .replace(/^```[\w-]*\n?/gm, "")
    .replace(/^---+$/gm, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/`/g, "")
    .replace(/\n{3,}/g, "\n\n")
    .trim();

function card(view: EditorView, pos: number, found: { text: string; source?: string }, word: string, on: Intelligence): HTMLElement {
  const dom = document.createElement("div");
  dom.className = "lsp-card";
  // The server's markdown, shown as text: nothing in it is made into markup.
  const code = dom.appendChild(document.createElement("pre"));
  code.textContent = plain(found.text);
  if (found.source) dom.appendChild(document.createElement("div")).textContent = found.source;
  const links = dom.appendChild(document.createElement("div"));
  links.className = "lsp-links";
  const link = (label: string, run: () => void) => {
    const b = links.appendChild(document.createElement("button"));
    b.type = "button";
    b.className = "link";
    b.textContent = label;
    b.onclick = () => {
      view.dispatch({ effects: closeHoverTooltips });
      run();
    };
  };
  const at = posAt(view.state.doc, pos);
  link(`Go to definition  ${comboLabel("Mod+KeyB", isMac())}`, () => on.definition(at, word));
  link(`Find usages  ${comboLabel("Alt+F7", isMac())}`, () => on.usages(at, word));
  link(`Rename  ${comboLabel("Shift+F6", isMac())}`, () => on.rename(at, word));
  link("Go to symbol", () => on.symbols());
  return dom;
}

export const wordAt = (state: EditorState, pos: number) => {
  const w = state.wordAt(pos);
  return w ? state.sliceDoc(w.from, w.to) : "";
};

/* The enclosing function or type, for the breadcrumb. */

const named = /^(Function|Class|Method|Type|Interface|Enum)(Declaration|Decl|Spec)$/;

export function symbolAt(state: EditorState, pos: number): string {
  const names: string[] = [];
  for (let node: ReturnType<typeof syntaxTree>["topNode"] | null = syntaxTree(state).resolveInner(pos, -1); node; node = node.parent) {
    if (!named.test(node.name)) continue;
    const name = ["VariableDefinition", "PropertyDefinition", "TypeDefinition", "DefName", "FieldName"].map((n) => node!.getChild(n)).find(Boolean);
    if (name) names.unshift(state.sliceDoc(name.from, name.to));
  }
  return names.join(" › ");
}

/* Completion */

/**
 * Asks the server what can be written at the cursor, after a word or a dot is
 * typed, or on Ctrl+Space. The list is filtered as the word grows, and asked
 * for again only when the server said it was incomplete.
 */
export function completionSource(on: () => Intelligence | undefined) {
  return async (ctx: CompletionContext): Promise<CompletionResult | null> => {
    const o = on();
    if (!o) return null;
    const word = ctx.matchBefore(/[\w$]+/);
    const dot = ctx.state.sliceDoc(ctx.pos - 1, ctx.pos) === ".";
    if (!word && !dot && !ctx.explicit) return null;
    const doc = ctx.state.doc;
    const found = await o.complete(posAt(doc, ctx.pos));
    if (!found || found.items.length === 0 || ctx.aborted) return null;
    const from = word?.from ?? ctx.pos;
    const options = found.items.map((it): Completion => {
      const option: Completion = { label: it.label, ...(it.detail ? { detail: it.detail } : {}) };
      const e = it.edit;
      if (!e) return { ...option, apply: it.text };
      // The server's own start, which may be before the word (a "fmt." it
      // writes too); the end is wherever the typing has got to.
      const start = offsetIn(doc, e.range.start);
      return {
        ...option,
        apply: (view, _c, _from, to) => {
          const at = Math.min(start, to);
          view.dispatch({ changes: { from: at, to, insert: e.newText }, selection: { anchor: at + e.newText.length }, userEvent: "input.complete" });
        },
      };
    });
    return { from, options, ...(found.incomplete ? {} : { validFor: /^[\w$]*$/ }) };
  };
}

/** The editor's side. The window is looked up late, as a kept state outlives it. */
export function intelligence(on: () => Intelligence | undefined): Extension {
  const ask = (view: EditorView, f: (on: Intelligence, at: LSPPosition, pos: number) => void) => {
    const o = on();
    if (!o) return false;
    const pos = view.state.selection.main.head;
    f(o, posAt(view.state.doc, pos), pos);
    return true;
  };
  return [
    diagnostics,
    fixes,
    autocompletion({ override: [completionSource(on)], icons: false }),
    hoverTooltip(async (view, pos) => {
      const o = on();
      const word = wordAt(view.state, pos);
      if (!o || !word) return null;
      const doc = view.state.doc;
      const found = await o.hover(posAt(doc, pos));
      // Typed on while it was looked up.
      if (!found || view.state.doc !== doc) return null;
      return { pos, above: false, create: () => ({ dom: card(view, pos, found, word, o) }) };
    }),
    keymap.of([
      { key: "Mod-b", run: (view) => ask(view, (o, at, pos) => o.definition(at, wordAt(view.state, pos))) },
      { key: "Alt-F7", run: (view) => ask(view, (o, at, pos) => o.usages(at, wordAt(view.state, pos))) },
      { key: "Shift-F6", run: (view) => ask(view, (o, at, pos) => o.rename(at, wordAt(view.state, pos))) },
      {
        key: "Alt-Enter",
        run: (view) =>
          ask(view, (o, _, pos) => {
            const { from, to } = view.state.selection.main;
            const doc = view.state.doc;
            // With nothing selected, it is the problem on the cursor's line that
            // is asked about: servers want its own range, not the line's.
            const cur = posAt(doc, pos);
            const here = view.state.field(diagnostics).list.filter((d) => d.range.start.line === cur.line);
            const found = here.find((d) => d.range.start.character <= cur.character && cur.character <= d.range.end.character) ?? here[0];
            const [a, b] = from === to && found ? [found.range.start, found.range.end] : [posAt(doc, from), posAt(doc, to)];
            void o.actions(a, b).then((list) => {
              if (view.state.doc === doc) view.dispatch({ effects: setFixes.of(fixMenu(pos, list, o)) });
            });
          }),
      },
      {
        key: "Escape",
        run: (view) => {
          view.dispatch({ effects: [closeHoverTooltips, setFixes.of(null)] });
          return false;
        },
      },
    ]),
    EditorView.domEventHandlers({
      mousedown(e, view) {
        const o = on();
        if (!o || e.button !== 0 || !(e.ctrlKey || e.metaKey)) return false;
        const pos = view.posAtCoords({ x: e.clientX, y: e.clientY });
        if (pos === null || !wordAt(view.state, pos)) return false;
        view.dispatch({ selection: { anchor: pos } });
        o.definition(posAt(view.state.doc, pos), wordAt(view.state, pos));
        e.preventDefault();
        return true;
      },
    }),
  ];
}
