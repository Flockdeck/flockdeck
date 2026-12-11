// What the review views read. Each reads it again after a check or a commit.
import type { BranchSummary, ChecksState, MergeState } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { stoppedWorking, vcsTouches } from "./model.ts";

type At = { projectId: string; checkout: string };

// project is the current one unless named.
function useReview<T>(checkout: string, skip: boolean, read: (at: At) => Promise<T>, project?: string) {
  const app = useApp();
  const picked = useAppPick("projectId", "projects", "sessions");
  const projectId = project ?? picked.projectId;
  const at = { projectId: projectId!, checkout };
  return useLoad(() => read(at), [projectId, checkout], {
    skip: skip || !projectId,
    follow: (again) => {
      const root = () => app.project?.root ?? "";
      // A commit in this checkout, or a change to the branch it merges into,
      // makes earlier results old. A session may commit with git itself, which
      // the host does not report, so its turn ending reads again too.
      const stopped = stoppedWorking(app.state.sessions ?? [], at, root);
      return [
        app.transport.on("check.changed", (r) => r.projectId === projectId && again()),
        app.transport.on("vcs.changed", (e) => vcsTouches(e, at, root()) && again()),
        app.transport.on("session.changed", (s) => stopped(s) && again()),
      ];
    },
  });
}

export function useChecks(checkout: string, project?: string) {
  const app = useApp();
  return useReview<ChecksState>(checkout, false, (at) => app.transport.call("checks.get", at), project);
}

/** What the checkout's branch holds that the project folder's does not. A watcher may read it. */
export function useBranchSummary(checkout: string, project?: string) {
  const app = useApp();
  return useReview<BranchSummary>(checkout, false, (at) => app.transport.call("vcs.branchSummary", at), project);
}

/** Merging is the Owner's, so a watcher reads nothing. */
export function useMerge(checkout: string) {
  const app = useApp();
  return useReview<MergeState>(checkout, app.watchOnly, (at) => app.transport.call("vcs.mergePreview", at));
}
