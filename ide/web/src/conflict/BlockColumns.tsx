// One conflict block in columns: yours, what both started from when git
// wrote it, and theirs, each with Keep.
import { Button } from "../controls/index.ts";
import { sideName, type Hunk, type Kept } from "./model.ts";

const keepLabel: Record<Kept, string> = { ours: "Keep yours", base: "Keep the original", theirs: "Keep theirs", both: "Keep both" };

/** The columns of block n. why, when set, is why Keep cannot be used. */
export function BlockColumns({ hunk, n, take, why }: { hunk: Hunk; n: number; take: (side: Kept) => void; why?: string | undefined }) {
  const columns: { side: Kept; title: string; text: string }[] = [
    { side: "ours", title: `${sideName(hunk, "ours")} (yours)`, text: hunk.ours },
    ...(hunk.base !== undefined ? [{ side: "base" as const, title: "Before both changes", text: hunk.base }] : []),
    { side: "theirs", title: `${sideName(hunk, "theirs")} (theirs)`, text: hunk.theirs },
  ];
  return (
    <div class={"conflict-sides" + (columns.length === 3 ? " is-three" : "")} role="group" aria-label={`Block ${n + 1}, line ${hunk.line}`}>
      {columns.map((c) => (
        <div class="conflict-side" key={c.side}>
          <div class="conflict-bar">
            <span>{c.title}</span>
            <Button small label={`${keepLabel[c.side]} for block ${n + 1}`} disabledReason={why} onClick={() => take(c.side)}>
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
