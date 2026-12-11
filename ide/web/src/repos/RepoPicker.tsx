// Which repository git works on, in a project folder that holds several. It
// is not drawn for a project that is one repository.
import { useApp, useAppPick } from "../app/ctx.ts";
import { chosenRepo, repoLabel, severalRepos } from "./repos.ts";

export function RepoPicker() {
  const app = useApp();
  const { repos, repo, checkout } = useAppPick("repos", "repo", "checkout");
  // A worktree that is open is git's checkout, whichever repository is picked.
  if (!severalRepos(repos) || checkout) return null;
  const picked = chosenRepo(repos, repo)?.path ?? "";
  return (
    <select class="input repo-picker" aria-label="Repository" value={picked} onInput={(e) => app.setRepo(e.currentTarget.value)}>
      {repos.map((r) => (
        <option key={r.path} value={r.path}>
          {repoLabel(r)}
        </option>
      ))}
    </select>
  );
}
