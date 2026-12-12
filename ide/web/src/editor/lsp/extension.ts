// Errors, hover and quick documentation, definition, implementations, usages,
// hierarchies, quick fixes, signatures and inlay hints in the editor.
import { Facet, StateEffect, StateField, type EditorState, type Extension, type Range } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, WidgetType, hoverTooltip, keymap, showTooltip, closeHoverTooltips, type Command, type DecorationSet, type Tooltip, type ViewUpdate } from "@codemirror/view";
import { syntaxTree } from "@codemirror/language";
import { autocompletion, type Completion, type CompletionContext, type CompletionResult } from "@codemirror/autocomplete";
import type { LSPAction, LSPCompletion, LSPCompletionDoc, LSPDiagnostic, LSPFold, LSPInlayHint, LSPPosition, LSPRange, LSPSignatureHelp, LSPTextEdit } from "../../../../proto/ts/proto.ts";
import { menuKey } from "../../app/arrows.ts";
import { comboLabel, editorKey } from "../../settings/model.ts";
import { isMac } from "../../app/ctx.ts";
import { serverFolding } from "./folds.ts";
import { offsetIn, posAt } from "./places.ts";
import type { Places } from "./model.ts";

/** What the editor asks of the window. */
export interface Intelligence {
  /** What is known about a place, or undefined for nothing. */
  hover(at: LSPPosition): Promise<{ text: string; source?: string } | undefined>;
  /** Goes to where a name is defined or implemented, or its type defined. */
  goTo(kind: Places, at: LSPPosition, word: string): void;
  usages(at: LSPPosition, word: string): void;
  /** Shows the callers or supertypes of what is at a place. */
  hierarchy(at: LSPPosition, kind: "calls" | "types"): void;
  /** Asks for a new name for what is at a place, and renames it. */
  rename(at: LSPPosition, word: string): void;
  symbols(): void;
  /**
   * The edits that format a range, or the whole file without one. Undefined
   * when the server could not, which has been said.
   */
  format(range: LSPRange | undefined, options: { tabSize: number; insertSpaces: boolean }): Promise<LSPTextEdit[] | undefined>;
  /** The pieces of code around a place, smallest first, or undefined when the server does not say. */
  selectionRanges(at: LSPPosition): Promise<LSPRange[] | undefined>;
  /** The lines that can be folded, or undefined when the server does not say. */
  folds(): Promise<LSPFold[] | undefined>;
  /** What can be written at a place, or undefined for nothing. */
  complete(at: LSPPosition): Promise<LSPCompletion | undefined>;
  /** The documentation of an item of a completion list, fetched when it is chosen; undefined for none. */
  completionDoc(list: number, item: number): Promise<LSPCompletionDoc | undefined>;
  actions(from: LSPPosition, to: LSPPosition): Promise<LSPAction[]>;
  /** Tidies the imports of the file, which ends at end, as its server would. */
  organizeImports(end: LSPPosition): void;
  apply(action: LSPAction): void;
  /** The signatures of the call being typed at a place, or undefined for none. */
  signature(at: LSPPosition): Promise<LSPSignatureHelp | undefined>;
  /** The server's inlay hints for a range, or undefined while they are off or there are none. */
  hints(range: LSPRange): Promise<LSPInlayHint[] | undefined>;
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
    box.appendChild(document.createElement("b")).textContent = comboLabel(editorKey("quickFix", isMac()), isMac());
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

/** Moves the caret to the next or previous error or warning in the file, round from the end; false with none. */
const problemStep =
  (step: 1 | -1): Command =>
  (view) => {
    const starts: number[] = [];
    const marks = view.state.field(diagnostics, false)?.marks;
    for (let it = marks?.iter(); it?.value; it.next()) if (!it.value.spec.widget && starts.at(-1) !== it.from) starts.push(it.from);
    if (!starts.length) return false;
    const at = view.state.selection.main.head;
    const to = step === 1 ? (starts.find((p) => p > at) ?? starts[0]!) : (starts.findLast((p) => p < at) ?? starts.at(-1)!);
    view.dispatch({ selection: { anchor: to }, scrollIntoView: true });
    return true;
  };

/** The editor keys that step between the file's problems. */
export const problemCommands = { nextProblem: problemStep(1), previousProblem: problemStep(-1) };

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

/** Whether a code action is a refactoring: of kind refactor, or refactor.something. */
export const isRefactor = (a: LSPAction) => a.kind === "refactor" || !!a.kind?.startsWith("refactor.");

/** What a list of code actions is called, and what is said when it is empty. */
const quickFixes = { label: "Quick fixes", none: "No quick fixes here" };
const refactorings = { label: "Refactorings", none: "No refactorings here" };

function fixMenu(pos: number, list: LSPAction[], on: Intelligence, what = quickFixes): Tooltip {
  return {
    pos,
    create(view) {
      const dom = document.createElement("div");
      dom.className = "lsp-fixes";
      // With nothing to choose, a note a screen reader reads out as it is
      // written, and the focus stays in the editor, where Esc closes it.
      if (list.length === 0) {
        dom.setAttribute("role", "status");
        return { dom, mount: () => void (dom.textContent = what.none) };
      }
      dom.setAttribute("role", "menu");
      dom.setAttribute("aria-label", what.label);
      const shut = () => {
        view.dispatch({ effects: setFixes.of(null) });
        view.focus();
      };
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
      dom.onkeydown = (e) => void menuKey(e, [...dom.querySelectorAll("button")], shut);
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
  const key = (id: "definition" | "usages" | "rename") => comboLabel(editorKey(id, isMac()), isMac());
  link(`Go to definition  ${key("definition")}`, () => on.goTo("definitions", at, word));
  link(`Find usages  ${key("usages")}`, () => on.usages(at, word));
  link(`Rename  ${key("rename")}`, () => on.rename(at, word));
  link("Go to symbol", () => on.symbols());
  return dom;
}

export const wordAt = (state: EditorState, pos: number) => {
  const w = state.wordAt(pos);
  return w ? state.sliceDoc(w.from, w.to) : "";
};

/* The enclosing functions and types, for the breadcrumb. */

const named = /^(Function|Class|Method|Type|Interface|Enum)(Declaration|Decl|Spec)$/;

/** A function or type the cursor is in, and where its name is, counted from 1. */
export interface Crumb {
  name: string;
  line: number;
  col: number;
}

/** The functions and types the cursor is in, outermost first. */
export function symbolsAt(state: EditorState, pos: number): Crumb[] {
  const crumbs: Crumb[] = [];
  for (let node: ReturnType<typeof syntaxTree>["topNode"] | null = syntaxTree(state).resolveInner(pos, -1); node; node = node.parent) {
    if (!named.test(node.name)) continue;
    const name = ["VariableDefinition", "PropertyDefinition", "TypeDefinition", "DefName", "FieldName"].map((n) => node!.getChild(n)).find(Boolean);
    if (!name) continue;
    const at = posAt(state.doc, name.from);
    crumbs.unshift({ name: state.sliceDoc(name.from, name.to), line: at.line + 1, col: at.character + 1 });
  }
  return crumbs;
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
    const fetch = docFetcher(o, found.list ?? 0);
    const options = found.items.map((it): Completion => {
      const info = it.doc ? () => completionDoc(it.doc!) : it.resolve ? () => fetch(it.resolve!, it.detail) : undefined;
      const option: Completion = { label: it.label, ...(it.detail ? { detail: it.detail } : {}), ...(info ? { info } : {}) };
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

/**
 * Fetches the documentation of the items of one list as each is chosen. Only
 * the last item asked about is shown: a reply for one the selection has moved
 * on from is dropped.
 */
export function docFetcher(o: Intelligence, list: number) {
  let asked = 0;
  return async (item: number, detail?: string): Promise<HTMLElement | null> => {
    const n = ++asked;
    const found = await o.completionDoc(list, item);
    if (n !== asked || !found?.doc) return null;
    return completionDoc(found.doc, detail ? undefined : found.detail);
  };
}

/**
 * A completion item's documentation, shown beside the list while the item is
 * chosen, under the detail when that came with the documentation.
 */
export function completionDoc(doc: string, detail?: string): HTMLElement {
  const dom = document.createElement("div");
  dom.className = "lsp-card lsp-completion-doc";
  if (detail) {
    const head = document.createElement("code");
    head.className = "lsp-completion-detail";
    head.textContent = detail;
    dom.append(head, "\n");
  }
  dom.append(plain(doc));
  return dom;
}

const asker = Facet.define<() => Intelligence | undefined, () => Intelligence | undefined>({
  combine: (all) => all[0] ?? (() => undefined),
});

/** How a command of the editor's reaches the window's intelligence. */
export const askerOf = (state: EditorState) => state.facet(asker);

/** A command that asks the window about the caret's place; false without a server. */
const asking =
  (f: (on: Intelligence, at: LSPPosition, pos: number, view: EditorView) => void): Command =>
  (view) => {
    const o = askerOf(view.state)();
    if (!o) return false;
    const pos = view.state.selection.main.head;
    f(o, posAt(view.state.doc, pos), pos, view);
    return true;
  };

/** The editor keys that ask the language server, for editorKeys. */
export const lspCommands = {
  definition: asking((o, at, pos, view) => o.goTo("definitions", at, wordAt(view.state, pos))),
  implementation: asking((o, at, pos, view) => o.goTo("implementations", at, wordAt(view.state, pos))),
  typeDefinition: asking((o, at, pos, view) => o.goTo("typeDefinitions", at, wordAt(view.state, pos))),
  callHierarchy: asking((o, at) => o.hierarchy(at, "calls")),
  typeHierarchy: asking((o, at) => o.hierarchy(at, "types")),
  quickDoc: asking((o, at, pos, view) => {
    const doc = view.state.doc;
    const word = wordAt(view.state, pos);
    void o.hover(at).then((found) => {
      if (view.state.doc === doc) view.dispatch({ effects: setDoc.of(found && word ? { pos, found, word, on: o } : null) });
    });
  }),
  usages: asking((o, at, pos, view) => o.usages(at, wordAt(view.state, pos))),
  rename: asking((o, at, pos, view) => o.rename(at, wordAt(view.state, pos))),
  quickFix: asking((o, _, pos, view) => {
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
  // Refactor This: the server's refactorings of the selection, or at the caret.
  refactorThis: asking((o, _, pos, view) => {
    const { from, to } = view.state.selection.main;
    const doc = view.state.doc;
    void o.actions(posAt(doc, from), posAt(doc, to)).then((list) => {
      if (view.state.doc === doc) view.dispatch({ effects: setFixes.of(fixMenu(pos, list.filter(isRefactor), o, refactorings)) });
    });
  }),
  signatureHelp: asking((o, at, pos, view) => askSignature(view, o, at, pos)),
  organizeImports: (view: EditorView) => {
    if (view.state.readOnly) return false;
    return asking((o) => o.organizeImports(posAt(view.state.doc, view.state.doc.length)))(view);
  },
};

/* Quick documentation: the hover card at the caret, until it moves or Escape */

const setDoc = StateEffect.define<{ pos: number; found: { text: string; source?: string }; word: string; on: Intelligence } | null>();

const quickDoc = StateField.define<Tooltip | null>({
  create: () => null,
  update(held, tr) {
    for (const e of tr.effects) {
      if (!e.is(setDoc)) continue;
      const shown = e.value;
      return shown && { pos: shown.pos, above: false, create: (view) => ({ dom: card(view, shown.pos, shown.found, shown.word, shown.on) }) };
    }
    return tr.docChanged || tr.selection ? null : held;
  },
  provide: (f) => showTooltip.from(f),
});

/* Signatures */

const setSignature = StateEffect.define<{ pos: number; help: LSPSignatureHelp } | null>();

/** The signature of the call being typed, shown above it until the call is closed or Escape. */
const signature = StateField.define<Tooltip | null>({
  create: () => null,
  update(held, tr) {
    for (const e of tr.effects) {
      if (!e.is(setSignature)) continue;
      const shown = e.value;
      return shown && shown.help.signatures.length ? { pos: shown.pos, above: true, create: () => ({ dom: signatureCard(shown.help) }) } : null;
    }
    return held && tr.docChanged ? { ...held, pos: tr.changes.mapPos(held.pos) } : held;
  },
  provide: (f) => showTooltip.from(f),
});

function askSignature(view: EditorView, o: Intelligence, at: LSPPosition, pos: number): void {
  const doc = view.state.doc;
  void o.signature(at).then((help) => {
    // Typed on while it was asked: the next keystroke asks again.
    if (view.state.doc === doc) view.dispatch({ effects: setSignature.of(help ? { pos, help } : null) });
  });
}

/** The likeliest signature, its current parameter in bold, and its documentation. */
export function signatureCard(help: LSPSignatureHelp): HTMLElement {
  const sig = help.signatures[help.active] ?? help.signatures[0]!;
  const dom = document.createElement("div");
  dom.className = "lsp-card lsp-signature";
  const line = dom.appendChild(document.createElement("pre"));
  const param = sig.params[help.parameter];
  if (param) {
    line.append(sig.label.slice(0, param.start));
    line.appendChild(document.createElement("b")).textContent = sig.label.slice(param.start, param.end);
    line.append(sig.label.slice(param.end));
  } else line.textContent = sig.label;
  if (help.signatures.length > 1) dom.appendChild(document.createElement("div")).textContent = `${help.active + 1} of ${help.signatures.length} signatures`;
  if (sig.doc) dom.appendChild(document.createElement("div")).textContent = plain(sig.doc);
  return dom;
}

/** Typing ( or , asks for the call's signature; once it is shown, each change asks again. */
const signatureOnTyping = ViewPlugin.fromClass(
  class {
    update(u: ViewUpdate) {
      if (!u.docChanged) return;
      let typed = "";
      for (const tr of u.transactions) if (tr.isUserEvent("input.type")) tr.changes.iterChanges((_a, _b, _c, _d, text) => (typed += text.toString()));
      const shown = u.state.field(signature) !== null;
      if (!shown && !/[(,]$/.test(typed)) return;
      const o = askerOf(u.state)();
      if (!o) return;
      const pos = u.state.selection.main.head;
      const at = posAt(u.state.doc, pos);
      // After the update: a dispatch inside one is refused.
      queueMicrotask(() => askSignature(u.view, o, at, pos));
    }
  },
);

/* Inlay hints */

class Hint extends WidgetType {
  constructor(readonly hint: LSPInlayHint) {
    super();
  }
  override eq(o: Hint): boolean {
    return o.hint.label === this.hint.label && o.hint.kind === this.hint.kind && o.hint.padLeft === this.hint.padLeft && o.hint.padRight === this.hint.padRight;
  }
  toDOM(): HTMLElement {
    const el = document.createElement("span");
    el.className = "lsp-hint";
    // Read with the code would double it: the hint says what the code already does.
    el.setAttribute("aria-hidden", "true");
    el.textContent = (this.hint.padLeft ? " " : "") + this.hint.label + (this.hint.padRight ? " " : "");
    return el;
  }
}

const setHints = StateEffect.define<LSPInlayHint[]>();

const hints = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(held, tr) {
    for (const e of tr.effects) {
      if (!e.is(setHints)) continue;
      const doc = tr.state.doc;
      const marks = e.value
        .filter((h) => h.position.line < doc.lines)
        .map((h) => Decoration.widget({ widget: new Hint(h), side: 1 }).range(offsetIn(doc, h.position)));
      return Decoration.set(marks, true);
    }
    return tr.docChanged ? held.map(tr.changes) : held;
  },
  provide: (f) => EditorView.decorations.from(f),
});

// How long after typing stops the hints are asked for again.
const hintPause = 400;

/** Asks for the hints of the lines on screen when it opens, after typing pauses and after a scroll. */
const hintsOnScreen = ViewPlugin.fromClass(
  class {
    timer: ReturnType<typeof setTimeout> | undefined;
    asked = 0;
    constructor(readonly view: EditorView) {
      this.soon(0);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged) this.soon(hintPause);
    }
    soon(ms: number) {
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.ask(), ms);
    }
    ask() {
      const o = askerOf(this.view.state)();
      if (!o) return;
      const { state, viewport } = this.view;
      const doc = state.doc;
      const range = { start: posAt(doc, viewport.from), end: posAt(doc, viewport.to) };
      const n = ++this.asked;
      void o.hints(range).then((list) => {
        // An older answer, or one for a text since changed, is not drawn.
        if (n === this.asked && this.view.state.doc === doc) this.view.dispatch({ effects: setHints.of(list ?? []) });
      });
    }
    destroy() {
      clearTimeout(this.timer);
    }
  },
);

/**
 * Asks for inlay hints again, as when they are turned on or off: off, the
 * window answers none and the hints go.
 */
export function refreshHints(view: EditorView): void {
  view.plugin(hintsOnScreen)?.soon(0);
}

/** The editor's side. The window is looked up late, as a kept state outlives it. */
export function intelligence(on: () => Intelligence | undefined): Extension {
  return [
    asker.of(on),
    diagnostics,
    fixes,
    signature,
    signatureOnTyping,
    quickDoc,
    hints,
    hintsOnScreen,
    serverFolding(() => on()?.folds()),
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
      {
        key: "Escape",
        run: (view) => {
          view.dispatch({ effects: [closeHoverTooltips, setFixes.of(null), setSignature.of(null), setDoc.of(null)] });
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
        o.goTo("definitions", posAt(view.state.doc, pos), wordAt(view.state, pos));
        e.preventDefault();
        return true;
      },
    }),
  ];
}
