// Which repository a new worktree is of, in a project folder that holds
// several: New worktree, New session and the phone's Start ask it the same way.
// A session can also be given the other repositories it works in, for one
// branch in each: a worktree set.
import { useEffect, useId, useState } from "preact/hooks";
import { MaxSetRepos, type Repo } from "../../../proto/ts/proto.ts";
import { useAppPick } from "../app/ctx.ts";
import { Checkbox, Select } from "../controls/index.ts";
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

/** The repositories a session works in besides the one chosen, each given the same new branch. */
export interface SetChoice {
  /** The others ticked, in the order of the list. */
  also: string[];
  tick: (repo: string, on: boolean) => void;
}

/** The others ticked, none at first; the one chosen is never among them. */
export function useSetChoice(choice: RepoChoice): SetChoice {
  const [ticked, setTicked] = useState<string[]>([]);
  // A repository chosen as the session's own is no longer one of the others,
  // and stays unticked if another is chosen after.
  useEffect(() => {
    if (ticked.includes(choice.repo)) setTicked((list) => list.filter((r) => r !== choice.repo));
  }, [choice.repo]);
  const also = (choice.repos ?? []).map((r) => r.path).filter((r) => r !== choice.repo && ticked.includes(r));
  return { also, tick: (repo, on) => setTicked((list) => (on ? [...list, repo] : list.filter((r) => r !== repo))) };
}

/** What sessions.start says of the repositories: one, or with others ticked, all of them for a worktree set. */
export const setParam = (choice: RepoChoice, set: SetChoice): { repo?: string; repos?: string[] } =>
  set.also.length ? { repos: [choice.repo, ...set.also] } : repoParam(choice.repo);

/** A box for each other repository, drawn only when there is a choice. */
export function SetPicks({ choice, set }: { choice: RepoChoice; set: SetChoice }) {
  const hint = useId();
  if (!choice.repos) return null;
  const others = choice.repos.filter((r) => r.path !== choice.repo);
  const full = set.also.length + 1 >= MaxSetRepos;
  return (
    <div class="field" role="group" aria-label="Also work in" aria-describedby={hint}>
      <span class="field-label">Also work in</span>
      {others.map((r) => {
        const on = set.also.includes(r.path);
        return (
          <Checkbox
            key={r.path}
            label={repoLabel(r)}
            checked={on}
            disabledReason={!on && full ? `A worktree set holds at most ${MaxSetRepos} repositories.` : undefined}
            onChange={(v) => set.tick(r.path, v)}
          />
        );
      })}
      <span class="muted hint" id={hint}>Each one ticked gets the same branch in its own worktree, reviewed and merged on its own.</span>
    </div>
  );
}
