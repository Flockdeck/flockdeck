// The project's branches, as a pick or a check of a new name reads them.
import type { BranchList } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { useLoad, type Loaded } from "../app/load.ts";

/** The project's branches, read again after a git change; a watching device may read them. */
export const useBranchList = (app: Controller, projectId: string | undefined, skip = false): Loaded<BranchList> =>
  useLoad(() => app.transport.call("vcs.branches", { projectId: projectId! }), [projectId], {
    skip: skip || !projectId,
    // Each pick and the worktree actions read the same list: one call for all.
    share: `vcs.branches\n${projectId}`,
    follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && again())],
  });
