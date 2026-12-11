// Test functions in the editor: a run mark in the gutter beside each func
// TestX, FuzzX and ExampleX of a _test.go file, as in JetBrains editors. A
// click on it, or a right-click, opens what can be done with the test; the
// keys run or debug the test the caret is in.
import { Facet, RangeSet, StateField, type EditorState } from "@codemirror/state";
import { GutterMarker, gutter, type EditorView } from "@codemirror/view";
import { testFuncOf } from "../testing/tests.ts";

/** What the editor offers for a test: run or debug it, or a menu of both at a place. */
export interface TestActions {
  run(test: string, how: "run" | "debug"): void;
  menu(test: string, at: { x: number; y: number }): void;
}

const actions = Facet.define<TestActions, TestActions | undefined>({ combine: (v) => v[0] });

class RunMark extends GutterMarker {
  constructor(readonly test: string) {
    super();
  }
  override eq(other: RunMark) {
    return other.test === this.test;
  }
  override toDOM() {
    const el = document.createElement("span");
    el.className = "cm-test-run";
    el.dataset.test = this.test;
    el.title = `Run or debug ${this.test}`;
    el.textContent = "▶";
    return el;
  }
}

// The marks, found again when the text changes.
const marks = (state: EditorState) => {
  const out = [];
  for (let n = 1; n <= state.doc.lines; n++) {
    const line = state.doc.line(n);
    if (!line.text.startsWith("func ")) continue;
    const test = testFuncOf(line.text);
    if (test) out.push(new RunMark(test).range(line.from));
  }
  return RangeSet.of(out);
};

const marksField = StateField.define<RangeSet<RunMark>>({
  create: marks,
  update: (m, tr) => (tr.docChanged ? marks(tr.state) : m),
});

const testAt = (state: EditorState, from: number): string | undefined => {
  let found: string | undefined;
  state.field(marksField, false)?.between(from, from, (start, _, v) => {
    if (start === from) found = v.test;
  });
  return found;
};

// The mark clicked names its test; a click beside it, on its line.
const open = (view: EditorView, from: number, e: Event) => {
  const test = (e.target as HTMLElement).closest<HTMLElement>(".cm-test-run")?.dataset.test || testAt(view.state, from);
  const a = view.state.facet(actions);
  if (!test || !a) return false;
  e.preventDefault();
  e.stopPropagation();
  const r = (e.target as Element).getBoundingClientRect();
  a.menu(test, { x: r.right, y: r.top });
  return true;
};

const testGutter = gutter({
  class: "cm-tests",
  markers: (v) => v.state.field(marksField),
  initialSpacer: () => new RunMark(""),
  domEventHandlers: {
    mousedown: (view, block, e) => (e as MouseEvent).button === 0 && open(view, block.from, e),
    contextmenu: (view, block, e) => open(view, block.from, e),
  },
});

/** The run marks of a test file, with what they offer. */
export const testMarks = (a: TestActions) => [marksField, testGutter, actions.of(a)];

/**
 * The test function the caret is in: the nearest func above it, if that
 * func is a test.
 */
export function testAtCaret(state: EditorState): string | undefined {
  for (let n = state.doc.lineAt(state.selection.main.head).number; n >= 1; n--) {
    const text = state.doc.line(n).text;
    if (text.startsWith("func ")) return testFuncOf(text);
  }
  return undefined;
}

const caretCommand = (how: "run" | "debug") => (view: EditorView) => {
  const a = view.state.facet(actions);
  if (!a) return false;
  const test = testAtCaret(view.state);
  if (test) a.run(test, how);
  return !!test;
};

/** The editor's keys for the test at the caret. */
export const runTestAtCaret = caretCommand("run");
export const debugTestAtCaret = caretCommand("debug");
