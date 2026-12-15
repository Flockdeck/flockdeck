// The operation under way in a folder, as its status says it: small, for the
// phone's home, which shows it without the rest of the git tools.
import type { Operation, StatusResult } from "../../../proto/ts/proto.ts";

const names: Record<Operation, string> = { merge: "Merge", "cherry-pick": "Cherry-pick", revert: "Revert", rebase: "Rebase", bisect: "Bisect" };

/** The operation under way. A Watch device is told only of a merge. */
export function underWay(s: StatusResult): Operation | undefined {
  return s.operation ?? (s.merging ? "merge" : undefined);
}

/** The title of an operation under way, as "Merge in progress". */
export const operationTitle = (op: Operation): string => `${names[op]} in progress`;
