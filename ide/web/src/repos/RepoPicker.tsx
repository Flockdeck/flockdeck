// Which repository Changes shows, in a project folder that holds several:
// all of them, grouped, or one, which git then works on. It is not drawn for
// a project that is one repository.
import { useApp, useAppPick } from "../app/ctx.ts";
import { repoLabel, severalRepos } from "./repos.ts";

export function RepoPicker() {
  const app = useApp();
  const { repos, changesRepo, checkout } = useAppPick("repos", "changesRepo", "checkout");
  // A worktree that is open is git's checkout, whichever repository is picked.
  if (!severalRepos(repos) || checkout) return null;
  return (
    <select class="input repo-picker" aria-label="Repository" value={changesRepo ?? ""} onInput={(e) => app.setChangesRepo(e.currentTarget.value || undefined)}>
      <option value="">All repositories</option>
      {repos.map((r) => (
        <option key={r.path} value={r.path}>
          {repoLabel(r)}
        </option>
      ))}
    </select>
  );
}
