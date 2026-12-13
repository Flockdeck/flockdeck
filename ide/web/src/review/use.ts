// What the review views read. Each reads it again after a check or a commit.
import type { BranchSummary, ChecksState, MergeState } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { stoppedWorking, vcsTouches } from "./model.ts";

type At = { projectId: string; checkout: string };

// Views of one checkout's review read it with one call; name is the read's.
// Paused, as when scrolled away, events read nothing until it is shown. The
// project is the current one unless named.
type Opts = { paused?: boolean; project?: string };

function useReview<T>(checkout: string, skip: boolean, name: string, read: (at: At) => Promise<T>, { paused = false, project }: Opts = {}) {
  const app = useApp();
  const picked = useAppPick("projectId", "projects");
  const projectId = project ?? picked.projectId;
  const at = { projectId: projectId!, checkout };
  return useLoad(() => read(at), [projectId, checkout, name], {
    skip: skip || !projectId,
    share: `${name}\n${projectId}\n${checkout}`,
    paused,
    follow: (again) => {
      // The root of the project read, which need not be the one open.
      const root = () => app.state.projects?.find((p) => p.id === projectId)?.root ?? "";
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

export function useChecks(checkout: string, opts: Opts = {}) {
  const app = useApp();
  return useReview<ChecksState>(checkout, false, "checks.get", (at) => app.transport.call("checks.get", at), opts);
}

/** What the checkout's branch holds that the project folder's does not. A watcher may read it. */
export function useBranchSummary(checkout: string, opts: Opts = {}) {
  const app = useApp();
  return useReview<BranchSummary>(checkout, false, "vcs.branchSummary", (at) => app.transport.call("vcs.branchSummary", at), opts);
}

/** Merging is the Owner's, so a watcher reads nothing. */
/** With ignoreSpace, changes of whitespace alone are left out of the diffs. */
export function useMerge(checkout: string, opts: Opts & { ignoreSpace?: boolean } = {}) {
  const app = useApp();
  const space = opts.ignoreSpace ? { ignoreSpace: true } : {};
  return useReview<MergeState>(checkout, app.watchOnly, opts.ignoreSpace ? "vcs.mergePreview ignoreSpace" : "vcs.mergePreview", (at) => app.transport.call("vcs.mergePreview", { ...at, ...space }), opts);
}

/**
 * The merge preview without its diffs, for a view of the counts: the diffs
 * can be half a megabyte, read again on every change while an agent works.
 */
export function useMergeSummary(checkout: string, opts: Opts = {}) {
  const app = useApp();
  return useReview<MergeState>(checkout, app.watchOnly, "vcs.mergePreview summary", (at) => app.transport.call("vcs.mergePreview", { ...at, summary: true }), opts);
}
