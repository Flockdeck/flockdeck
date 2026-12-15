// One conflict in columns: one side, what both started from when git
// wrote it, and the other side, each with Keep.
import { Button } from "../controls/index.ts";
import { sideTitle, type Hunk, type Kept, type Sides } from "./model.ts";

/** The columns of block n, titled by the sides' names. why, when set, is why Keep cannot be used. */
export function BlockColumns({ hunk, n, take, why, sides }: { hunk: Hunk; n: number; take: (side: Kept) => void; why?: string | undefined; sides: Sides }) {
  const keepLabel: Record<Kept, string> = { ours: `Keep ${sides.ours}`, base: "Keep the original", theirs: `Keep ${sides.theirs}`, both: "Keep both" };
  const columns: { side: Kept; title: string; text: string }[] = [
    { side: "ours", title: sideTitle(sides.ours), text: hunk.ours },
    ...(hunk.base !== undefined ? [{ side: "base" as const, title: "Before both changes", text: hunk.base }] : []),
    { side: "theirs", title: sideTitle(sides.theirs), text: hunk.theirs },
  ];
  return (
    <div class={"conflict-sides" + (columns.length === 3 ? " is-three" : "")} role="group" aria-label={`Conflict ${n + 1}, line ${hunk.line}`}>
      {columns.map((c) => (
        <div class="conflict-side" key={c.side}>
          <div class="conflict-bar">
            <span>{c.title}</span>
            <Button small label={`${keepLabel[c.side]} for conflict ${n + 1}`} disabledReason={why} onClick={() => take(c.side)}>
              Keep
            </Button>
          </div>
          {hunk.ambiguous ? (
            <pre>Not shown: see the result below.</pre>
          ) : (
            <pre class={"conflict-lines" + (c.side === "base" ? " is-base" : "")}>
              {c.text
                .replace(/\r?\n$/, "")
                .split("\n")
                .map((l, i) => (
                  <div key={i}>{l}</div>
                ))}
            </pre>
          )}
        </div>
      ))}
    </div>
  );
}
