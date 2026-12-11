// Which repository a new worktree is of, in a project folder that holds
// several: New worktree, New session and the phone's Start ask it the same way.
import { useState } from "preact/hooks";
import type { Repo } from "../../../proto/ts/proto.ts";
import { useAppPick } from "../app/ctx.ts";
import { Select } from "../controls/index.ts";
import { chosenRepo, repoLabel, severalRepos } from "./repos.ts";

export interface RepoChoice {
  /** The repositories to choose from; none when there is no choice. */
  repos: readonly Repo[] | undefined;
  /** The one chosen; "" when there is no choice. */
  repo: string;
  pick: (repo: string) => void;
}

/** The choice, at first the repository git works on, which follows the file open; none while off. */
export function useRepoChoice(on = true): RepoChoice {
  const { repos, repo: current } = useAppPick("repos", "repo");
  const [picked, pick] = useState<string>();
  if (!on || !severalRepos(repos)) return { repos: undefined, repo: "", pick };
  return { repos, repo: picked ?? chosenRepo(repos, current)?.path ?? "", pick };
}

/** The field that makes the choice, drawn only when there is one. */
export function RepoSelect({ choice }: { choice: RepoChoice }) {
  if (!choice.repos) return null;
  return <Select label="Repository" value={choice.repo} options={choice.repos.map((r) => ({ value: r.path, label: repoLabel(r) }))} onInput={choice.pick} />;
}

/** What a request says of the repository chosen. */
export const repoParam = (repo: string): { repo?: string } => (repo ? { repo } : {});
