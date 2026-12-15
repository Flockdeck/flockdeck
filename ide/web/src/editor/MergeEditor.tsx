// The merge editor: yours, the result and theirs side by side, lined up by
// conflict block. The result is the file with git's markers, and is edited;
// yours and theirs are the result with each block still marked taken as one
// side. The gutter beside each block takes yours, theirs or both into the
// result, and Ctrl+F7 and Ctrl+Shift+F7 (Cmd on a Mac) go to the next and
// previous block.
import { sideTitle } from "../conflict/model.ts";
import { useEffect, useMemo, useRef } from "preact/hooks";
import { Compartment, EditorState, RangeSetBuilder, type Extension } from "@codemirror/state";
import { Decoration, EditorView, GutterMarker, drawSelection, gutter, keymap, lineNumbers, type Command } from "@codemirror/view";
import { caretBlinkRate } from "../app/motion.ts";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { look } from "./CodeEditor.tsx";
import { editorKeys } from "./keys.ts";
import { highlight, readOnlyText } from "./readonly.ts";
import { syncText } from "./buffertext.ts";
import { syntaxOf } from "./syntax.ts";
import { isMac } from "../app/ctx.ts";
import { alignedLine, panes, type Pane, type Panes } from "../conflict/model.ts";

/** What a gutter button takes into the result for a block. */
export type Take = "ours" | "theirs" | "both";

export interface MergeEditorProps {
  path: string;
  /** The result, with git's markers. */
  text: string;
  /** The sides' names, as Sides gives them: each pane's title, and what its gutter takes. */
  names: [ours: string, theirs: string];
  /** The block shown as the current one, by its place among the blocks. */
  current: number;
  /** Changed to put the caret on the current block and bring it into view, as opening does. */
  go: number;
  readOnly: boolean;
  onChange: (text: string) => void;
  onTake: (block: number, side: Take) => void;
  /** The caret moved into another block, or a key moved it there. */
  onCurrent: (block: number) => void;
}

/** A gutter button beside the first line of a block. */
class TakeMarker extends GutterMarker {
  constructor(
    readonly label: string,
    readonly sign: string,
    readonly run: () => void,
  ) {
    super();
  }
  override eq(other: TakeMarker) {
    return other.label === this.label && other.sign === this.sign;
  }
  override toDOM() {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "merge-take";
    b.textContent = this.sign;
    b.title = this.label;
    b.setAttribute("aria-label", this.label);
    // The gutter is hidden from screen readers, so its buttons are not Tab
    // stops either: the banner above has the same for the current block.
    b.tabIndex = -1;
    // The editor would take the press as a click in its text.
    b.addEventListener("mousedown", (e) => e.preventDefault());
    b.addEventListener("click", () => this.run());
    return b;
  }
}

const takes: Record<Pane, { side: Take; sign: string }> = {
  left: { side: "ours", sign: "»" },
  mid: { side: "both", sign: "+" },
  right: { side: "theirs", sign: "«" },
};

/** What a pane's gutter button does, by the sides' names. */
const verb = (pane: Pane, names: readonly [string, string]): string => (pane === "left" ? `Take ${names[0]}` : pane === "right" ? `Take ${names[1]}` : "Keep both");

const blockLine = Decoration.line({ class: "merge-block" });
const currentLine = Decoration.line({ class: "is-current" });

/** The block lines of a pane, marked, and the gutter that takes them. */
function blockMarks(p: Panes, pane: Pane, doc: EditorState["doc"], names: readonly [string, string], take: ((block: number, side: Take) => void) | undefined): Extension {
  const lines = new RangeSetBuilder<Decoration>();
  const buttons = new RangeSetBuilder<GutterMarker>();
  const t = takes[pane];
  for (const s of p.segments) {
    if (s.block === undefined) continue;
    const { start, count } = s[pane];
    for (let l = start; l < start + count && l <= doc.lines; l++) lines.add(doc.line(l).from, doc.line(l).from, blockLine);
    if (take && start <= doc.lines) {
      const block = s.block;
      buttons.add(doc.line(start).from, doc.line(start).from, new TakeMarker(`${verb(pane, names)} for conflict ${block + 1}`, t.sign, () => take(block, t.side)));
    }
  }
  const markers = buttons.finish();
  return [EditorView.decorations.of(lines.finish()), take ? gutter({ class: "merge-gutter", markers: () => markers }) : []];
}

/** The current block's lines of a pane, apart from the others' so that moving between blocks marks only these. */
function currentMarks(p: Panes, pane: Pane, doc: EditorState["doc"], current: number): Extension {
  const s = p.segments.find((x) => x.block === current);
  if (!s) return [];
  const lines = new RangeSetBuilder<Decoration>();
  const { start, count } = s[pane];
  for (let l = start; l < start + count && l <= doc.lines; l++) lines.add(doc.line(l).from, doc.line(l).from, currentLine);
  return EditorView.decorations.of(lines.finish());
}

const allPanes = ["left", "mid", "right"] as const;

/** The block the line of pane is in, if any. */
const blockAt = (p: Panes, pane: Pane, line: number) =>
  p.segments.find((s) => s.block !== undefined && line >= s[pane].start && line < s[pane].start + Math.max(1, s[pane].count))?.block;

export function MergeEditor(props: MergeEditorProps) {
  const host = useRef<HTMLDivElement>(null);
  const views = useRef<Record<Pane, EditorView>>(undefined);
  const latest = useRef(props);
  latest.current = props;
  const p = useMemo(() => panes(props.text), [props.text]);
  const laid = useRef(p);
  laid.current = p;
  const marks = useRef<Record<Pane, Compartment>>({ left: new Compartment(), mid: new Compartment(), right: new Compartment() });
  const currents = useRef<Record<Pane, Compartment>>({ left: new Compartment(), mid: new Compartment(), right: new Compartment() });
  const writable = useRef(new Compartment());
  // Each pane's text as last put in it or read from it, so that a render with
  // the same text compares no documents.
  const shown = useRef<Record<Pane, string>>({ left: "", mid: "", right: "" });
  // The scroll position put in each pane, so that the scroll event it causes
  // is not followed back.
  const placed = useRef<Partial<Record<Pane, number>>>({});
  // Set while the panes are changed from here, so that their own updates and
  // scrolls are not taken as the user's.
  const quiet = useRef(false);

  // The caret to block's first line in the result, and the block in view.
  const goTo = (block: number) => {
    const v = views.current;
    const s = laid.current.segments.find((x) => x.block === block);
    if (!v || !s) return;
    const at = v.mid.state.doc.line(Math.min(s.mid.start, v.mid.state.doc.lines)).from;
    v.mid.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: "start", yMargin: 24 }) });
    latest.current.onCurrent(block);
  };
  const step =
    (by: 1 | -1): Command =>
    (view) => {
      const v = views.current;
      const blocks = laid.current.segments.flatMap((s) => (s.block === undefined ? [] : [s]));
      if (!v || blocks.length === 0) return true;
      const pane = (Object.keys(v) as Pane[]).find((k) => v[k] === view) ?? "mid";
      const line = alignedLine(laid.current, pane, view.state.doc.lineAt(view.state.selection.main.head).number, "mid");
      const next = by > 0 ? blocks.find((s) => s.mid.start > line) : blocks.findLast((s) => s.mid.start + Math.max(1, s.mid.count) <= line);
      // From the last block, the first is next, and the other way round.
      const wrapped = by > 0 ? blocks[0] : blocks[blocks.length - 1];
      const to = next ?? wrapped;
      if (to?.block !== undefined) goTo(to.block);
      return true;
    };

  useEffect(() => {
    const mac = isMac();
    const keys = editorKeys({ nextConflict: step(1), previousConflict: step(-1) }, mac);
    const first = latest.current;
    // Every pane splits lines as the model does, on the result's own line
    // ending, which typing in the result keeps.
    const make = (pane: Pane, doc: string, extensions: Extension[]) =>
      new EditorView({ doc, extensions: [keys, EditorState.lineSeparator.of(laid.current.eol), marks.current[pane].of([]), currents.current[pane].of([]), ...extensions], parent: host.current!.querySelector(`[data-pane=${pane}]`)! });
    shown.current = { left: laid.current.left, mid: first.text, right: laid.current.right };
    const v: Record<Pane, EditorView> = {
      left: make("left", laid.current.left, readOnlyText(first.path, sideTitle(first.names[0]))),
      mid: make("mid", first.text, [
        lineNumbers(),
        drawSelection({ cursorBlinkRate: caretBlinkRate() }),
        history(),
        keymap.of([...defaultKeymap, ...historyKeymap]),
        syntaxOf(first.path),
        look,
        writable.current.of(EditorState.readOnly.of(first.readOnly)),
        EditorView.contentAttributes.of({ "aria-label": "Result" }),
        EditorView.updateListener.of((u) => {
          if (quiet.current) return;
          if (u.docChanged) latest.current.onChange((shown.current.mid = u.state.sliceDoc()));
          else if (u.selectionSet) {
            const block = blockAt(laid.current, "mid", u.state.doc.lineAt(u.state.selection.main.head).number);
            if (block !== undefined && block !== latest.current.current) latest.current.onCurrent(block);
          }
        }),
      ]),
      right: make("right", laid.current.right, readOnlyText(first.path, sideTitle(first.names[1]))),
    };
    views.current = v;
    const stop = highlight(first.path, [v.left, v.mid, v.right]);
    // Scrolling one pane scrolls the others to the lines beside its top line.
    // The scroll that causes in them comes as an event of their own, maybe a
    // frame later: it is known by the position put there, and not followed.
    const follow = (from: Pane) => () => {
      const src = v[from];
      const was = placed.current[from];
      delete placed.current[from];
      // Within a pixel: the browser may round what was put to device pixels.
      if (quiet.current || (was !== undefined && Math.abs(was - src.scrollDOM.scrollTop) < 1)) return;
      const top = src.state.doc.lineAt(src.lineBlockAtHeight(src.scrollDOM.scrollTop).from).number;
      for (const to of allPanes) {
        if (to === from) continue;
        const dst = v[to];
        const line = Math.min(alignedLine(laid.current, from, top, to), dst.state.doc.lines);
        const at = dst.lineBlockAt(dst.state.doc.line(line).from).top;
        const before = dst.scrollDOM.scrollTop;
        dst.scrollDOM.scrollTop = at;
        // What the browser kept, which near a short pane's end is less than
        // was put; unmoved, it sends no event to wait for.
        if (dst.scrollDOM.scrollTop !== before) placed.current[to] = dst.scrollDOM.scrollTop;
      }
    };
    const listeners = allPanes.map((pane) => {
      const f = follow(pane);
      v[pane].scrollDOM.addEventListener("scroll", f);
      return () => v[pane].scrollDOM.removeEventListener("scroll", f);
    });
    return () => {
      for (const off of listeners) off();
      stop();
      for (const view of Object.values(v)) view.destroy();
      views.current = undefined;
    };
  }, [props.path]);

  // The texts, when the result changes: a pane whose text is the one shown,
  // such as the result just typed in, is left alone.
  useEffect(() => {
    const v = views.current;
    if (!v) return;
    quiet.current = true;
    const texts: Record<Pane, string> = { left: p.left, mid: props.text, right: p.right };
    for (const pane of allPanes) {
      if (texts[pane] === shown.current[pane]) continue;
      const view = v[pane];
      if (!syncText(view, texts[pane])) view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: view.state.toText(texts[pane]) } });
      shown.current[pane] = texts[pane];
    }
    quiet.current = false;
  }, [p, props.text]);

  // The blocks and their gutter, when they move or the result's being editable changes.
  useEffect(() => {
    const v = views.current;
    if (!v) return;
    const take = props.readOnly ? undefined : (block: number, side: Take) => latest.current.onTake(block, side);
    quiet.current = true;
    for (const pane of allPanes) v[pane].dispatch({ effects: marks.current[pane].reconfigure(blockMarks(p, pane, v[pane].state.doc, props.names, take)) });
    v.mid.dispatch({ effects: writable.current.reconfigure(EditorState.readOnly.of(props.readOnly)) });
    quiet.current = false;
  }, [p, props.readOnly, props.names[0], props.names[1]]);

  // The current block, when the caret or a key moves to another.
  useEffect(() => {
    const v = views.current;
    if (!v) return;
    quiet.current = true;
    for (const pane of allPanes) v[pane].dispatch({ effects: currents.current[pane].reconfigure(currentMarks(p, pane, v[pane].state.doc, props.current)) });
    quiet.current = false;
  }, [p, props.current]);

  // On opening too, so that the caret starts on the first block.
  useEffect(() => goTo(props.current), [props.go]);

  return (
    <div class="merge-panes" ref={host}>
      <div class="merge-title">{sideTitle(props.names[0])}</div>
      <div class="merge-title">Result, editable</div>
      <div class="merge-title">{sideTitle(props.names[1])}</div>
      <div class="merge-pane editor" data-pane="left" />
      <div class="merge-pane editor" data-pane="mid" />
      <div class="merge-pane editor" data-pane="right" />
    </div>
  );
}
