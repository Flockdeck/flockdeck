// CodeMirror, kept in step with a buffer. The buffer is the truth: the editor
// writes to it as the user types, and is replaced only when the buffer's text
// was changed from outside it.
import { useEffect, useId, useRef } from "preact/hooks";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { useMenu, type MenuItem } from "../app/bits.tsx";
import { editorItems } from "./menu.ts";
import { Compartment, EditorState, type Extension, type StateEffect } from "@codemirror/state";
import { EditorView, drawSelection, highlightActiveLine, highlightActiveLineGutter, keymap, lineNumbers } from "@codemirror/view";
import { caretBlinkRate } from "../app/motion.ts";
import { defaultKeymap, history, historyKeymap, indentWithTab, moveLineDown, moveLineUp, toggleBlockComment, toggleComment } from "@codemirror/commands";
import { joinLines, toggleCase } from "./textops.ts";
import { clipLabel, clips, keepClips, pasteText } from "./clips.ts";
import { surround, surroundFor } from "../templates/surround.ts";
import { HighlightStyle, bracketMatching, codeFolding, foldAll, foldGutter, indentOnInput, indentUnit, syntaxHighlighting, unfoldAll, unfoldCode } from "@codemirror/language";
import { search, searchKeymap } from "@codemirror/search";
import { tags } from "@lezer/highlight";
import type { LSPDiagnostic } from "../../../proto/ts/proto.ts";
import { intelligence, lspCommands, problemCommands, refreshHints, setDiagnostics, symbolsAt, type Crumb, type Intelligence } from "./lsp/extension.ts";
import { keepLineCounts, offsetIn, posAt } from "./lsp/places.ts";
import { indentOf } from "./indent.ts";
import { changedField, setChanged } from "./changed.ts";
import { coverageGutter, setCoverage } from "./coverage.ts";
import type { CoverSpan } from "../../../proto/ts/proto.ts";
import { bookmarkGutter, bookmarkLines, fromOutside, setBookmarkNames, setBookmarks } from "./bookmarks.ts";
import { liveTemplates } from "../templates/expand.ts";
import type { LiveTemplate } from "../../../proto/ts/proto.ts";
import { debugTestAtCaret, runTestAtCaret, testMarks } from "./testmarks.ts";
import type { RunActions } from "../testing/marks.ts";
import { breakpointGutter, breakpoints as breakpointMarks, setLooks, setStopped, stoppedField } from "./breakpoints.ts";
import type { Look } from "./linemarks.ts";
import { blameField, blameGutter, blameOf, commitAt, setBlame } from "./blame.ts";
import type { BlameResult, CommitInfo } from "../../../proto/ts/proto.ts";
import { allOccurrences, carets, dropOccurrence, nextOccurrence, selectedOf } from "./carets.ts";
import type { Selected } from "../app/controller.ts";
import { editorKeys } from "./keys.ts";
import { foldEnclosing } from "./folding.ts";
import { extendSelection, growing, shrinkSelection } from "./grow.ts";
import { duplicate, selectedLines } from "./lines.ts";
import { bufferText, syncText } from "./buffertext.ts";
import { shortId } from "../gitlog/model.ts";
import { stickyLines } from "./sticky.ts";
import { formatCode } from "./lsp/format.ts";
import { loadSyntax, syntax, syntaxOf } from "./syntax.ts";

const highlight = HighlightStyle.define([
  { tag: [tags.keyword, tags.modifier], color: "var(--tx-hi)", fontWeight: "var(--fw-strong)" },
  { tag: [tags.string, tags.regexp], color: "var(--str)" },
  { tag: [tags.comment], color: "var(--com)" },
  { tag: [tags.function(tags.variableName), tags.function(tags.propertyName), tags.number, tags.link], color: "var(--lk)" },
]);

const theme = EditorView.theme(
  {
    // Before the active line, which draws over it.
    ".cm-changed": { backgroundColor: "var(--add)", boxShadow: "inset 3px 0 0 var(--bl)" },
    "&": { height: "100%", backgroundColor: "var(--ed)", color: "var(--code)", fontSize: "var(--fs-code)" },
    ".cm-scroller": { fontFamily: "var(--mono)", lineHeight: "var(--lh-code)" },
    ".cm-gutters": { backgroundColor: "var(--ed)", color: "var(--mu)", border: "none" },
    ".cm-activeLine, .cm-activeLineGutter": { backgroundColor: "var(--cur)" },
    ".cm-cursor": { borderLeftColor: "var(--tx)" },
    "&.cm-focused .cm-selectionBackground, .cm-selectionBackground": { backgroundColor: "var(--sel)" },
    ".cm-panels": { backgroundColor: "var(--pn)", color: "var(--tx)" },
    ".cm-foldGutter .cm-gutterElement": { padding: "0 var(--s-4)", cursor: "pointer" },
    ".cm-bookmark": { color: "var(--lk)", padding: "0 2px", fontSize: "0.8em" },
    ".cm-coverage .cm-gutterElement": { padding: "0 2px 0 0" },
    ".cm-cover": { display: "inline-block", width: "var(--s-4)", height: "100%" },
    ".cm-cover-covered": { backgroundColor: "var(--ok)" },
    // Half each, as yellow is kept for waiting and decisions.
    ".cm-cover-partial": { background: "linear-gradient(var(--ok) 50%, var(--bad) 50%)" },
    // Dashed, so that it is told from covered by its shape as well as its colour.
    ".cm-cover-missed": { background: "repeating-linear-gradient(var(--bad) 0 3px, transparent 3px 6px)" },
    ".cm-breakpoints .cm-gutterElement": { cursor: "pointer", padding: "0 2px" },
    ".cm-breakpoint": { color: "var(--bad)", fontSize: "0.8em" },
    // A breakpoint the debugger did not take, such as on a line with no code.
    ".cm-breakpoint.cm-bp-off": { color: "transparent", WebkitTextStroke: "1px var(--bad)" },
    // A breakpoint with a condition or hit count.
    ".cm-breakpoint.cm-bp-if::after": { content: '"?"', fontSize: "0.7em", verticalAlign: "super" },
    ".cm-tests .cm-gutterElement": { cursor: "pointer", padding: "0 2px" },
    ".cm-test-run": { color: "var(--ok)", fontSize: "0.75em" },
    ".cm-stopped": { backgroundColor: "var(--sel)", boxShadow: "inset 3px 0 0 var(--y)" },
    ".cm-foldPlaceholder": { backgroundColor: "var(--pn)", border: "none", color: "var(--mu)", padding: "0 var(--s-4)" },
  },
  { dark: true },
);

/** What the editor's screen reader hears of the keys: Tab indents, so it says how to leave. */
export const editorKeysText = "Tab indents. Press Escape, then Tab, to move on from the editor. F6 moves to the next part of the window.";

export const look: Extension = [theme, syntaxHighlighting(highlight)];

// The state of a file's editor is kept in the buffers while the file is held,
// so undo and the cursor survive switching tabs. The listener is looked up
// through a box, so a kept state reports to whichever component shows it now.
interface Box {
  current: CodeEditorProps;
  /** Shows a menu of the component that shows the editor now. */
  showMenu?: (at: { x: number; y: number }, items: MenuItem[], label?: string) => void;
  /** The text this editor last gave the buffer: one that differs came from another view. */
  sent?: string;
  /** The element that says how to leave the editor from the keyboard. */
  keysId?: string;
}
interface Kept {
  state: EditorState;
  box: Box;
}

interface CodeEditorProps {
  id: string;
  path: string;
  text: string;
  revision: number;
  readOnly: boolean;
  /** Where to put the cursor, as git, search and language servers count lines. */
  line?: number | undefined;
  col?: number | undefined;
  /** Called as the cursor is put there, so it is put there once. */
  onJumped?: () => void;
  /** Errors and answers from a language server, for a file one reads. */
  diagnostics?: LSPDiagnostic[] | undefined;
  /** The bookmarked lines, counted from 1, each with its mnemonic if it has one. */
  bookmarks?: readonly { line: number; mnemonic?: string | undefined }[] | undefined;
  /** Called with the bookmarked lines when edits here move them. */
  onBookmarks?: (lines: number[]) => void;
  /** The lines with a breakpoint, counted from 1; none given, no breakpoint gutter. */
  breakpoints?: readonly number[] | undefined;
  /** Called with the breakpoint lines when a click, a key or an edit changes them. */
  onBreakpoints?: (lines: number[]) => void;
  /** How breakpoints that are not plain look: hollow, conditional or logging. */
  breakpointLooks?: readonly { line: number; look: Look }[] | undefined;
  /** A right-click on a line of the breakpoint gutter. */
  onBreakpointMenu?: (line: number) => void;
  /** For a test file: running or debugging a test function, and the items of its run mark's menu. */
  tests?: RunActions | undefined;
  /** The person's live templates; none given, Tab writes only the editor's own. */
  templates?: readonly LiveTemplate[] | undefined;
  /** The line the program stopped on, if it is in this file. */
  stopped?: number | undefined;
  /** Lines that differ from the last commit. */
  changed?: readonly number[] | undefined;
  /** The lines the latest coverage run measured, while coverage is shown. */
  coverage?: readonly CoverSpan[] | undefined;
  intelligence?: Intelligence | undefined;
  /** What the context menu offers for the file, after the editing items. */
  /** The menu's items for the file, given the lines the selection covers. */
  fileItems?: ((lines: { start: number; end: number }) => MenuItem[]) | undefined;
  /** The annotate gutter, shown while this is set. */
  annotate?: Annotate | undefined;
  /** The functions and types the cursor is in, outermost first. */
  onSymbol?: (crumbs: Crumb[]) => void;
  onChange: (text: string) => void;
  /** Where the caret is, from 1, and what is selected when more than a caret is. */
  onCursor: (line: number, col: number, selected?: Selected) => void;
}

/** A blame of text, the file as it was on disk when the blame was read. */
export interface Annotate {
  blame: BlameResult;
  text: string;
  open: (c: CommitInfo) => void;
}

/** What each of the editor's own keys does. */
export const editorCommands = {
  nextOccurrence,
  dropOccurrence,
  allOccurrences,
  fold: foldEnclosing,
  unfold: unfoldCode,
  foldAll,
  unfoldAll,
  format: formatCode,
  duplicate,
  comment: toggleComment,
  blockComment: toggleBlockComment,
  joinLines,
  toggleCase,
  moveLineUp,
  moveLineDown,
  extendSelection,
  shrinkSelection,
  toggleBreakpoint: breakpointMarks.toggleAtCaret,
  ...problemCommands,
  runTest: runTestAtCaret,
  debugTest: debugTestAtCaret,
  ...lspCommands,
};

const writable = new Compartment();
const annotations = new Compartment();
const locked = (ro: boolean) => [EditorState.readOnly.of(ro), EditorView.editable.of(!ro)];
const gutter = new Compartment();
const debugMarks = new Compartment();
const testRuns = new Compartment();
const coverMarks = new Compartment();
const testsIn = (box: Box) =>
  testMarks({
    find: (lines) => box.current.tests?.find(lines) ?? [],
    run: (name, how) => box.current.tests?.run(name, how),
    menu: (name, at) => box.showMenu?.(at, box.current.tests?.items(name) ?? []),
  });
const foldMarkers = (on: boolean) => (on ? foldGutter() : []);
const sticky = new Compartment();
const stickyOn = (on: boolean) => (on ? stickyLines : []);

/** A command that opens a menu of edits at the caret, in an editor that can be changed. */
const menuAtCaret =
  (box: Box, label: string, items: (v: EditorView) => MenuItem[]) =>
  (v: EditorView): boolean => {
    if (v.state.readOnly || !box.showMenu) return false;
    const at = v.coordsAtPos(v.state.selection.main.head);
    box.showMenu(
      { x: at?.left ?? 0, y: at?.bottom ?? 0 },
      items(v).map((i) => ({ ...i, run: () => (i.run(), v.focus()) })),
      label,
    );
    return true;
  };

function create(box: Box, markers: boolean, stuck: boolean, text = box.current.text): EditorState {
  const p = box.current;
  return EditorState.create({
    doc: text,
    extensions: [
      bufferText(text, (now) => {
        box.sent = now;
        box.current.onChange(now);
      }),
      // Breakpoints left of the line numbers, as in JetBrains editors.
      debugMarks.of(p.breakpoints ? breakpointGutter((line) => box.current.onBreakpointMenu?.(line)) : []),
      stoppedField,
      testRuns.of(p.tests ? testsIn(box) : []),
      lineNumbers(),
      bookmarkGutter,
      codeFolding(),
      // The gutters, in this order after the line numbers: folding, then blame.
      gutter.of(foldMarkers(markers)),
      // Coverage last, next to the text, as in JetBrains editors.
      coverMarks.of(p.coverage ? coverageGutter : []),
      sticky.of(stickyOn(stuck)),
      annotations.of([]),
      changedField,
      blameField,
      highlightActiveLine(),
      highlightActiveLineGutter(),
      drawSelection({ cursorBlinkRate: caretBlinkRate() }),
      carets,
      growing,
      history(),
      indentOnInput(),
      bracketMatching(),
      search({ top: true }),
      indentUnit.of(indentOf(text, p.path)),
      EditorState.tabSize.of(4),
      editorKeys(
        {
          ...editorCommands,
          pasteFromHistory: menuAtCaret(box, "Paste from history", (v) => {
            const texts = clips.list();
            return texts.length
              ? texts.map((t) => ({ label: clipLabel(t), run: () => pasteText(v, t) }))
              : [{ label: "Nothing copied in the editor yet", disabled: true, run: () => {} }];
          }),
          surroundWith: menuAtCaret(box, "Surround with", (v) => surroundFor(box.current.path).map((t) => ({ label: t.label, run: () => surround(v, t) }))),
          // The keyboard's way to the breakpoint dialog the gutter's right-click opens.
          editBreakpoint: (v) => {
            const open = box.current.onBreakpointMenu;
            if (!open || !box.current.breakpoints) return false;
            open(v.state.doc.lineAt(v.state.selection.main.head).number);
            return true;
          },
        },
        isMac(),
      ),
      keepClips(),
      liveTemplates(() => ({ path: box.current.path, mine: box.current.templates ?? [] })),
      keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap, indentWithTab]),
      keepLineCounts,
      syntaxOf(p.path),
      intelligence(() => box.current.intelligence),
      look,
      // The file's path now, as a move changes it under a kept state.
      EditorView.contentAttributes.of(() => ({ "aria-label": box.current.path, "aria-describedby": box.keysId ?? "" })),
      writable.of(locked(p.readOnly)),
      EditorView.updateListener.of((u) => {
        if (u.docChanged) {
          const was = bookmarkLines(u.startState);
          const now = bookmarkLines(u.state);
          if (was.join() !== now.join()) box.current.onBookmarks?.(now);
        }
        // A click, Ctrl+F8 or an edit moved them; one set from the props is not told back.
        const fromProps = u.transactions.some((tr) => tr.effects.some((e) => e.is(breakpointMarks.set)));
        if (!fromProps && u.state.field(breakpointMarks.field, false) && u.startState.field(breakpointMarks.field, false)) {
          const now = breakpointMarks.lines(u.state);
          if (breakpointMarks.lines(u.startState).join() !== now.join()) box.current.onBreakpoints?.(now);
        }
        if (u.selectionSet || u.docChanged || u.focusChanged) {
          const head = u.state.selection.main.head;
          const at = posAt(u.state.doc, head);
          box.current.onCursor(at.line + 1, at.character + 1, selectedOf(u.state));
          box.current.onSymbol?.(symbolsAt(u.state, head));
        }
      }),
    ],
  });
}

export function CodeEditor(props: CodeEditorProps) {
  const app = useApp();
  const { buffers } = app;
  const { foldGutter: markers, inlayHints, stickyLines: stuck } = useAppPick("settings").settings.editor;
  const menu = useMenu();
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView>(undefined);
  const latest = useRef<Box>({ current: props });
  latest.current.current = props;
  latest.current.showMenu = menu.show;
  const keysId = useId();
  latest.current.keysId = keysId;

  useEffect(() => {
    const old = buffers.editors.get(props.id) as Kept | undefined;
    // A kept state is only good if it still holds the buffer's text.
    const usable = old && old.state.sliceDoc() === props.text;
    const box = usable ? old.box : latest.current;
    box.current = props;
    box.showMenu = menu.show;
    box.keysId = keysId;
    latest.current = box;
    const v = new EditorView({ state: usable ? old.state : create(box, markers, stuck), parent: host.current! });
    view.current = v;
    v.dispatch({ effects: writable.reconfigure(locked(props.readOnly)) });
    let live = true;
    loadSyntax(props.path, () => v.state, (language) => live && v.dispatch({ effects: syntax.reconfigure(language) }));
    return () => {
      live = false;
      // Not for a file that was closed, which is why the editor is going.
      // A file that moved keeps it under where it went, for the tab that follows it.
      const to = buffers.get(props.id) ? props.id : buffers.takeMove(props.id);
      if (to) buffers.editors.set(to, { state: v.state, box });
      v.destroy();
    };
  }, [props.id]);

  // A new revision is text from disk or a change made for the editor; other
  // text it did not send is an edit in another view of the file, such as a
  // comparison beside it, and is shown here before it can be typed over.
  // The buffer is read as it is now, not as it was drawn: a key typed between
  // the drawing and this effect has gone to the buffer already, and the text
  // drawn would undo it.
  useEffect(() => {
    const v = view.current!;
    const text = buffers.get(props.id)?.text ?? props.text;
    // A file whose line endings changed on disk (a checkout with autocrlf, a
    // tool that rewrote it) would keep the old ones and show stray \r.
    if (!syncText(v, text, fromOutside.of(true))) v.setState(create(latest.current, markers, stuck, text));
    latest.current.sent = text;
  }, [props.revision, props.text === latest.current.sent ? undefined : props.text]);

  useEffect(() => {
    view.current!.dispatch({ effects: setDiagnostics.of(props.diagnostics ?? []) });
  }, [props.id, props.diagnostics, props.revision]);

  useEffect(() => {
    view.current!.dispatch({ effects: setChanged.of(props.changed ?? []) });
  }, [props.id, props.changed, props.revision]);

  useEffect(() => {
    const spans = props.coverage;
    view.current!.dispatch({ effects: spans ? [coverMarks.reconfigure(coverageGutter), setCoverage.of(spans)] : coverMarks.reconfigure([]) });
  }, [props.id, props.coverage]);

  useEffect(() => {
    const v = view.current!;
    const marks = props.bookmarks ?? [];
    const lines = marks.map((m) => m.line);
    const names = new Map(marks.flatMap((m) => (m.mnemonic ? [[m.line, m.mnemonic] as const] : [])));
    const effects: StateEffect<unknown>[] = [setBookmarkNames.of(names)];
    if (bookmarkLines(v.state).join() !== [...lines].sort((a, b) => a - b).join()) effects.push(setBookmarks.of(lines));
    v.dispatch({ effects });
  }, [props.id, (props.bookmarks ?? []).map((m) => `${m.line}${m.mnemonic ?? ""}`).join()]);

  useEffect(() => {
    const v = view.current!;
    const lines = props.breakpoints;
    const on = !!v.state.field(breakpointMarks.field, false);
    if (!lines) return void (on && v.dispatch({ effects: debugMarks.reconfigure([]) }));
    if (!on) v.dispatch({ effects: debugMarks.reconfigure(breakpointGutter((line) => latest.current.current.onBreakpointMenu?.(line))) });
    if (breakpointMarks.lines(v.state).join() !== [...lines].sort((a, b) => a - b).join()) v.dispatch({ effects: breakpointMarks.set.of(lines) });
  }, [props.id, props.breakpoints === undefined, (props.breakpoints ?? []).join()]);

  useEffect(() => {
    view.current!.dispatch({ effects: testRuns.reconfigure(props.tests ? testsIn(latest.current) : []) });
  }, [props.id, !props.tests]);

  useEffect(() => {
    view.current!.dispatch({ effects: setLooks.of(props.breakpointLooks ?? []) });
  }, [props.id, JSON.stringify(props.breakpointLooks ?? [])]);

  useEffect(() => {
    view.current!.dispatch({ effects: setStopped.of(props.stopped) });
    if (props.stopped) view.current!.dispatch({ effects: EditorView.scrollIntoView(view.current!.state.doc.line(Math.min(props.stopped, view.current!.state.doc.lines)).from, { y: "center" }) });
  }, [props.id, props.stopped]);

  useEffect(() => {
    view.current!.dispatch({ effects: writable.reconfigure(locked(props.readOnly)) });
  }, [props.readOnly]);

  useEffect(() => {
    view.current!.dispatch({ effects: gutter.reconfigure(foldMarkers(markers)) });
  }, [props.id, markers]);

  useEffect(() => {
    view.current!.dispatch({ effects: sticky.reconfigure(stickyOn(stuck)) });
  }, [props.id, stuck]);

  // Turned on or off, the hints are asked for again: off, none come.
  useEffect(() => {
    if (view.current) refreshHints(view.current);
  }, [inlayHints]);

  useEffect(() => {
    const v = view.current!;
    const a = props.annotate;
    v.dispatch({
      effects: [
        annotations.reconfigure(a ? blameGutter((c) => latest.current.current.annotate?.open(c)) : []),
        setBlame.of(a ? blameOf(a.blame, a.text, v.state.doc) : null),
      ],
    });
  }, [props.id, props.annotate]);

  useEffect(() => {
    const v = view.current!;
    if (!props.line) return;
    const at = offsetIn(v.state.doc, { line: Math.max(1, props.line) - 1, character: Math.max(0, (props.col ?? 1) - 1) });
    // Before the cursor moves: clearing the place also clears the cursor shown.
    props.onJumped?.();
    v.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: "center" }) });
    v.focus();
  }, [props.id, props.line, props.col]);

  const onMenu = (e: MouseEvent) => {
    const v = view.current;
    if (!v) return;
    const m = e as MouseEvent;
    const pointed = m.clientX > 0 || m.clientY > 0;
    let pos = v.state.selection.main.head;
    if (pointed) {
      // A right click outside the selection moves the cursor there first.
      const at = v.posAtCoords({ x: m.clientX, y: m.clientY });
      const { from, to } = v.state.selection.main;
      if (at !== null && (at < from || at > to)) v.dispatch({ selection: { anchor: at } });
      if (at !== null) pos = at;
    }
    const c = pointed ? undefined : v.coordsAtPos(pos);
    const p = latest.current.current;
    const blamed = p.annotate && commitAt(v.state.field(blameField), v.state.doc.lineAt(pos).number);
    const file = [...(p.fileItems?.(selectedLines(v.state)) ?? []), ...(blamed ? [{ label: `Show commit ${shortId(blamed.id)}`, run: () => p.annotate?.open(blamed) }] : [])];
    menu.open(e, editorItems(v, pos, p.intelligence, (t) => app.say(t), file), c ? { x: c.left, y: c.bottom } : undefined);
  };
  return (
    // The menu is beside CodeMirror's element, which it owns.
    <div class="editor-menu" onContextMenu={onMenu}>
      <div class="editor" ref={host} />
      <span class="sr" id={keysId}>
        {editorKeysText}
      </span>
      {menu.node}
    </div>
  );
}
