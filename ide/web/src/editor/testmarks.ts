// What can run, in the editor: a run mark in the gutter beside each Go test
// function, a Go program's func main, and each node --test or vitest test,
// as in JetBrains editors. A click on it, or a right-click, opens what can be
// done with it; the keys run or debug the test the caret is in.
import { Facet, RangeSet, StateEffect, StateField, type EditorState } from "@codemirror/state";
import { GutterMarker, ViewPlugin, gutter, type EditorView } from "@codemirror/view";
import { foundAt, nameText, type Finder, type Found } from "../testing/marks.ts";

/** What the editor offers for what a file can run: run or debug it, or a menu of both at a place. */
export interface TestActions {
  find: Finder;
  run(name: string[], how: "run" | "debug"): void;
  menu(name: string[], at: { x: number; y: number }): void;
}

const actions = Facet.define<TestActions, TestActions | undefined>({ combine: (v) => v[0] });

class RunMark extends GutterMarker {
  constructor(readonly name: string[]) {
    super();
  }
  override eq(other: RunMark) {
    return nameText(other.name) === nameText(this.name);
  }
  override toDOM() {
    const el = document.createElement("span");
    el.className = "cm-test-run";
    el.dataset.name = JSON.stringify(this.name);
    el.title = this.name.length ? `Run or debug ${nameText(this.name)}` : "";
    el.textContent = "\u25b6";
    return el;
  }
}

const found = (state: EditorState): Found[] => state.facet(actions)?.find(state.doc.iterLines()) ?? [];

// The marks, found again when the text changes, or what finds them does, as
// when a file kept open is renamed from main.go to main_test.go.
const marks = (state: EditorState) =>
  RangeSet.of(found(state).flatMap((f) => (f.name ? [new RunMark(f.name).range(state.doc.line(f.line).from)] : [])));

/**
 * Past this many lines a file's marks move with an edit and are found again
 * once typing pauses: reading every line at each keystroke slowed typing in a
 * 50,000-line file.
 */
export const findAtOnceLines = 5000;
/** How long typing pauses before a long file's marks are found again, in ms. */
export const findAgainMs = 300;
const findAgain = StateEffect.define<null>();

const marksField = StateField.define<RangeSet<RunMark>>({
  create: marks,
  update: (m, tr) => {
    if (tr.startState.facet(actions) !== tr.state.facet(actions) || tr.effects.some((e) => e.is(findAgain))) return marks(tr.state);
    if (!tr.docChanged) return m;
    return tr.state.doc.lines > findAtOnceLines ? m.map(tr.changes) : marks(tr.state);
  },
});

const findWhenPaused = ViewPlugin.fromClass(
  class {
    timer: ReturnType<typeof setTimeout> | undefined;
    constructor(readonly view: EditorView) {}
    update(u: { docChanged: boolean; state: EditorState }) {
      if (!u.docChanged || u.state.doc.lines <= findAtOnceLines) return;
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.view.dispatch({ effects: findAgain.of(null) }), findAgainMs);
    }
    destroy() {
      clearTimeout(this.timer);
    }
  },
);

const nameAt = (state: EditorState, from: number): string[] | undefined => {
  let name: string[] | undefined;
  state.field(marksField, false)?.between(from, from, (start, _, v) => {
    if (start === from) name = v.name;
  });
  return name;
};

// The mark clicked names what it runs; a click beside it, its line's.
const markName = (e: Event): string[] | undefined => {
  const data = (e.target as HTMLElement).closest<HTMLElement>(".cm-test-run")?.dataset.name;
  return data ? (JSON.parse(data) as string[]) : undefined;
};

const open = (view: EditorView, from: number, e: Event) => {
  const name = markName(e) ?? nameAt(view.state, from);
  const a = view.state.facet(actions);
  if (!name?.length || !a) return false;
  e.preventDefault();
  e.stopPropagation();
  const r = (e.target as Element).getBoundingClientRect();
  a.menu(name, { x: r.right, y: r.top });
  return true;
};

const testGutter = gutter({
  class: "cm-tests",
  markers: (v) => v.state.field(marksField),
  initialSpacer: () => new RunMark([]),
  domEventHandlers: {
    mousedown: (view, block, e) => (e as MouseEvent).button === 0 && open(view, block.from, e),
    contextmenu: (view, block, e) => open(view, block.from, e),
  },
});

/** The run marks of a file, with what they offer. */
export const testMarks = (a: TestActions) => [actions.of(a), marksField, findWhenPaused, testGutter];

/** What the caret is in that can run, as the file's finder reads it. */
export function testAtCaret(state: EditorState, find: Finder | undefined = state.facet(actions)?.find): string[] | undefined {
  if (!find) return undefined;
  return foundAt(find(state.doc.iterLines()), state.doc.lineAt(state.selection.main.head).number);
}

const caretCommand = (how: "run" | "debug") => (view: EditorView) => {
  const a = view.state.facet(actions);
  if (!a) return false;
  const name = testAtCaret(view.state);
  if (name) a.run(name, how);
  return !!name;
};

/** The editor's keys for the test at the caret. */
export const runTestAtCaret = caretCommand("run");
export const debugTestAtCaret = caretCommand("debug");
