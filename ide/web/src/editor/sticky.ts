// Sticky lines, as JetBrains editors have them: the first lines of the blocks
// the top of the editor is inside stay at the top while their body scrolls,
// and a click on one goes to it.
import { foldable } from "@codemirror/language";
import type { EditorState } from "@codemirror/state";
import { EditorView, ViewPlugin, type PluginValue } from "@codemirror/view";

// How far up a block's first line is looked for, and how many lines stick.
const reach = 2000;
const most = 3;

/** The numbers of the first lines of the blocks open at a line, outermost first: at most the innermost few. */
export function headersAt(state: EditorState, line: number, max = most): number[] {
  const at = state.doc.line(line);
  const found: number[] = [];
  for (let n = line - 1; n >= Math.max(1, line - reach); n--) {
    const head = state.doc.line(n);
    const range = foldable(state, head.from, head.to);
    // A block that ends on this line has closed by the time it is at the top.
    if (range && range.to > at.to) found.unshift(n);
  }
  return found.slice(-max);
}

class Sticky implements PluginValue {
  readonly dom: HTMLElement;
  #shown = "";
  // The answers for this state, by line: a scroll asks again for few lines.
  #known: { state: EditorState; lines: Map<number, number[]> } | undefined;

  constructor(readonly view: EditorView) {
    this.dom = document.createElement("div");
    this.dom.className = "cm-sticky";
    this.dom.addEventListener("mousedown", (e) => {
      const row = (e.target as HTMLElement).closest<HTMLElement>("[data-line]");
      if (!row) return;
      e.preventDefault();
      const line = view.state.doc.line(Number(row.dataset.line));
      view.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: "start" }) });
      view.focus();
    });
    view.dom.appendChild(this.dom);
    view.scrollDOM.addEventListener("scroll", this.measure);
    this.measure();
  }

  update() {
    this.measure();
  }

  readonly measure = () =>
    this.view.requestMeasure({
      key: this,
      read: (view) => {
        const top = view.scrollDOM.scrollTop;
        const height = view.defaultLineHeight;
        const lineAt = (y: number) => view.state.doc.lineAt(view.lineBlockAtHeight(y).from).number;
        const at = (line: number) => {
          if (this.#known?.state !== view.state) this.#known = { state: view.state, lines: new Map() };
          const known = this.#known.lines;
          if (!known.has(line)) known.set(line, headersAt(view.state, line));
          return known.get(line)!;
        };
        // The rows cover lines at the top, so the blocks are those open below them.
        const lines = at(lineAt(top + at(lineAt(top)).length * height));
        const gutters = view.dom.querySelector<HTMLElement>(".cm-gutters");
        return { lines, height, top: view.scrollDOM.offsetTop, left: gutters?.offsetWidth ?? 0, scrollLeft: view.scrollDOM.scrollLeft };
      },
      write: (m, view) => {
        const key = `${m.lines.join()}|${m.left}|${m.top}|${m.scrollLeft}`;
        if (key === this.#shown) return;
        this.#shown = key;
        this.dom.style.top = `${m.top}px`;
        this.dom.replaceChildren(
          ...m.lines.map((n) => {
            const row = document.createElement("div");
            row.dataset.line = String(n);
            row.className = "cm-sticky-line";
            row.style.height = `${m.height}px`;
            const number = document.createElement("span");
            number.className = "cm-sticky-number";
            number.style.width = `${m.left}px`;
            number.textContent = String(n);
            const text = document.createElement("span");
            text.className = "cm-sticky-text";
            text.style.transform = `translateX(${-m.scrollLeft}px)`;
            text.textContent = view.state.doc.line(n).text;
            row.append(number, text);
            return row;
          }),
        );
      },
    });

  destroy() {
    this.view.scrollDOM.removeEventListener("scroll", this.measure);
    this.dom.remove();
  }
}

export const stickyLines = [
  ViewPlugin.fromClass(Sticky),
  EditorView.theme({
    ".cm-sticky": { position: "absolute", left: 0, right: 0, zIndex: 3, backgroundColor: "var(--ed)", fontFamily: "var(--mono)", lineHeight: "var(--lh-code)" },
    ".cm-sticky:not(:empty)": { borderBottom: "1px solid var(--ln)", boxShadow: "var(--shadow-sticky)" },
    ".cm-sticky-line": { display: "flex", overflow: "hidden", whiteSpace: "pre", cursor: "pointer" },
    ".cm-sticky-line:hover": { backgroundColor: "var(--cur)" },
    ".cm-sticky-number": { flex: "none", textAlign: "right", paddingRight: "var(--s-4)", boxSizing: "border-box", color: "var(--mu)" },
    // The content's own left padding.
    ".cm-sticky-text": { paddingLeft: "var(--s-6)" },
  }),
];
