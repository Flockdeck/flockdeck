// Making a worktree on a new branch, pruning the entries of worktrees whose
// folders are gone, and removing the merged ones: the same form on the desk
// and the phone.
import { useState } from "preact/hooks";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { Button, ErrorText } from "../controls/index.ts";
import { branchError } from "../sessions/model.ts";
import { takenBranches } from "./model.ts";
import { visible } from "../app/text.ts";
import type { TreeActions } from "./actions.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useBranchList } from "../gitlog/useBranchList.ts";
import { RepoSelect, repoParam, useRepoChoice } from "../repos/RepoChoice.tsx";

export function NewWorktree(p: { act: TreeActions; class?: string }) {
  const app = useApp();
  const [branch, setBranch] = useState("");
  // In a project folder that holds repositories, which one the tree is of:
  // at first the one git works on, which follows the file open.
  const choice = useRepoChoice();
  const { repo } = choice;
  const repoBranches = useBranchList(app, p.act.projectId, app.watchOnly || !repo, repo).value?.branches;
  const trees = p.act.list.worktrees.filter((w) => (w.repo ?? "") === repo);
  const action = useAction();
  const why = app.whyReadOnly;
  const stale = p.act.stale;
  // A worktree is made on a new branch, so its name is checked against them all.
  const problem = branch ? branchError(branch, takenBranches(trees, repo ? (repoBranches ?? []) : p.act.branches)) : undefined;
  const blocked = why ?? (action.busy ? "Creating..." : !branch ? "Name the branch" : problem);
  const create = async () => {
    if (blocked) return;
    await action.run(async () => {
      await app.transport.call("vcs.worktrees.create", { projectId: p.act.projectId, ...repoParam(repo), branch });
      setBranch("");
      app.say(`Made a worktree ${repo ? `of ${visible(repo)} ` : ""}on the new branch ${visible(branch)}.`);
    });
    await app.forecast.load(p.act.projectId);
  };
  return (
    <>
      {/* Enter in the name makes it, as Create worktree does. */}
      <form class={p.class ?? "actions"} onSubmit={(e) => (e.preventDefault(), void create())}>
        <RepoSelect choice={choice} />
        <input
          class="input"
          aria-label="New branch name"
          placeholder="New branch name"
          aria-invalid={problem ? true : undefined}
          value={branch}
          onInput={(e) => setBranch(e.currentTarget.value)}
        />
        <Button submit disabledReason={blocked}>
          {action.busy ? "Creating..." : "Create worktree"}
        </Button>
        {stale.length > 0 && (
          <OwnerButton onClick={p.act.prune}>
            Prune {stale.length} stale...
          </OwnerButton>
        )}
        {p.act.merged.length > 0 && (
          <OwnerButton onClick={() => void p.act.removeMerged()}>
            Remove {p.act.merged.length} merged...
          </OwnerButton>
        )}
      </form>
      {problem && <ErrorText>{problem}</ErrorText>}
      {action.error && <ErrorText>{action.error}</ErrorText>}
    </>
  );
}
