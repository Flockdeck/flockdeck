// Coverage in the editor: a bar beside each line with code that the latest
// coverage run measured, green where the tests ran it, half green and half
// red where they ran some of it, red where they ran none. The marks move with the edits made here.
import { RangeSet, RangeSetBuilder, StateEffect, StateField, type EditorState } from "@codemirror/state";
import { GutterMarker, gutter } from "@codemirror/view";
import type { CoverSpan } from "../../../proto/ts/proto.ts";

const titles: Record<string, string> = { covered: "Covered by the tests", partial: "Partly covered by the tests", missed: "Not covered by the tests" };

class CoverMark extends GutterMarker {
  constructor(readonly state: string) {
    super();
  }
  override eq(other: CoverMark) {
    return other.state === this.state;
  }
  override toDOM() {
    const el = document.createElement("span");
    el.className = `cm-cover cm-cover-${this.state}`;
    el.title = titles[this.state] ?? this.state;
    return el;
  }
}

const marks: Record<string, CoverMark> = Object.fromEntries(Object.keys(titles).map((s) => [s, new CoverMark(s)]));

/** Puts the coverage marks on the lines of the spans. */
export const setCoverage = StateEffect.define<readonly CoverSpan[]>();

function place(state: EditorState, spans: readonly CoverSpan[]): RangeSet<GutterMarker> {
  const b = new RangeSetBuilder<GutterMarker>();
  // In order and once a line, as the builder needs.
  let last = 0;
  for (const s of [...spans].sort((a, c) => a.from - c.from)) {
    const mark = marks[s.state];
    const to = Math.min(s.to, state.doc.lines);
    if (!mark) continue;
    for (let n = Math.max(s.from, last + 1); n <= to; n++) b.add(state.doc.line(n).from, state.doc.line(n).from, mark);
    last = Math.max(last, to);
  }
  return b.finish();
}

const field = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(now, tr) {
    for (const e of tr.effects) if (e.is(setCoverage)) return place(tr.state, e.value);
    return now.map(tr.changes);
  },
});

/** The coverage gutter, next to the text. */
export const coverageGutter = [field, gutter({ class: "cm-coverage", markers: (v) => v.state.field(field) })];
