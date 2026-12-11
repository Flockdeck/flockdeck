// The project's branches, as a pick or a check of a new name reads them.
import type { BranchList } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { useAppPick } from "../app/ctx.ts";
import { useLoad, type Loaded } from "../app/load.ts";
import { chosenRepo, severalRepos } from "../repos/repos.ts";

/**
 * The branches of the project's repository, or of repo in a project folder
 * that holds several (the one git works on when not named), read again after
 * a git change; a watching device may read them.
 */
export function useBranchList(app: Controller, projectId: string | undefined, skip = false, repo?: string): Loaded<BranchList> {
  const { repos, repo: picked } = useAppPick("repos", "repo");
  const at = repo ?? (severalRepos(repos) ? (chosenRepo(repos, picked)?.path ?? "") : "");
  return useLoad(() => app.transport.call("vcs.branches", { projectId: projectId!, ...(at ? { repo: at } : {}) }), [projectId, at], {
    skip: skip || !projectId,
    // Each pick and the worktree actions read the same list: one call for all.
    share: `vcs.branches\n${projectId}\n${at}`,
    follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && again())],
  });
}
