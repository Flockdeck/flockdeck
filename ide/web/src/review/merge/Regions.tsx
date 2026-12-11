// Where a merge would conflict, before it is made: each region's file and
// line on the branch merged into, and what each branch has there.
import type { MergeState } from "../../../../proto/ts/proto.ts";
import { MaxConflictRegions } from "../../../../proto/ts/proto.ts";
import { plural, visible } from "../../app/text.ts";
import { regionsTitle } from "../model.ts";

export function ConflictRegions({ merge }: { merge: MergeState }) {
  const regions = merge.regions ?? [];
  if (regions.length === 0) return null;
  return (
    <details class="conflict-regions">
      <summary>{regionsTitle(merge)}</summary>
      {regions.map((r) => (
        <div class="conflict-region" key={`${r.path}:${r.line}`}>
          <b>
            {visible(r.path)}, line {r.line}
          </b>
          <span class="muted">{visible(merge.into)} has</span>
          <pre>{visible(r.ours) || "(nothing)"}</pre>
          <span class="muted">{visible(merge.branch)} has</span>
          <pre>{visible(r.theirs) || "(nothing)"}</pre>
        </div>
      ))}
      {regions.length === MaxConflictRegions && <span class="muted">Only the first {plural(MaxConflictRegions, "region")} are shown.</span>}
    </details>
  );
}
