// The rows of a side-by-side diff: a line's number, its sign, and its text on
// each side, with a hunk's heading across both.
import { LineNumber } from "../review/Comments.tsx";
import type { DiffLineAt } from "../review/draftComments.ts";
import type { Cell, Row } from "./diff.ts";

/** A changed line that can be picked for its hunk's action: whether it is, and how to change that. range: pick every line from the last one picked to this one. */
export interface Pick {
  on: boolean;
  toggle: (range: boolean) => void;
}

export function Half({ cell, sign, at, pick }: { cell: Cell | undefined; sign: "-" | "+"; at?: DiffLineAt; pick?: Pick }) {
  const kind = !cell ? " is-none" : !cell.changed ? "" : sign === "+" ? " is-added" : " is-removed";
  const mark = cell?.changed ? (sign === "+" ? "+" : "−") : "";
  return (
    <>
      {at ? <LineNumber at={at} class={"diff-num" + kind} /> : <span class={"diff-num" + kind}>{cell?.line}</span>}
      {pick && cell ? (
        <button
          type="button"
          class={"diff-sign diff-pick" + kind + (pick.on ? " is-on" : "")}
          aria-pressed={pick.on}
          aria-label={`${sign === "+" ? "Added" : "Removed"} line ${cell.line}`}
          title="Pick this line for the hunk's action. Shift picks every line from the last one picked."
          onClick={(e) => pick.toggle(e.shiftKey)}
          onKeyDown={(e) => {
            // Space picks as a click does; with Shift, the range a Shift click picks.
            if (e.key === " " && e.shiftKey) {
              e.preventDefault();
              pick.toggle(true);
            }
          }}
        >
          {pick.on ? "✓" : mark}
        </button>
      ) : (
        <span class={"diff-sign" + kind}>{mark}</span>
      )}
      <span class={"diff-text" + kind}>{cell?.text}</span>
    </>
  );
}

/** A diff's rows, read only. */
export function PlainRows({ rows }: { rows: Row[] }) {
  return (
    <div class="diff-rows">
      {rows.map((r, i) =>
        r.hunk !== undefined ? (
          <div class="diff-hunk" key={i}>
            <span class="grow">{r.hunk}</span>
          </div>
        ) : (
          <div class="diff-row" key={i}>
            <Half cell={r.left} sign="-" />
            <Half cell={r.right} sign="+" />
          </div>
        ),
      )}
    </div>
  );
}
