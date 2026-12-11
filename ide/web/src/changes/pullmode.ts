// How a project pulls a branch that has moved on as well as fallen behind:
// asked the first time, then remembered for the project.
import type { PullMode } from "../../../proto/ts/proto.ts";
import type { Storage } from "../app/storage.ts";

const key = (projectId: string) => "flockdeck.pullMode." + projectId;

/** The way chosen for the project, if one was. */
export function pullModeOf(storage: Storage, projectId: string): PullMode | undefined {
  const v = storage.getItem(key(projectId));
  return v === "merge" || v === "rebase" ? v : undefined;
}

/** Remembers mode for the project, or with none forgets it, so the next pull asks. */
export function rememberPullMode(storage: Storage, projectId: string, mode: PullMode | undefined): void {
  storage.setItem(key(projectId), mode ?? "");
}
