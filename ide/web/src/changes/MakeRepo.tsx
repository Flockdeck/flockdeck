// The way on from a project folder that is in no git repository: git init,
// from here, so the first project needs no terminal.
import { useState } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { whyHostCannot } from "../app/hostcaps.ts";
import { errorText } from "../app/errors.ts";
import { useOneAtATime } from "../app/action.ts";
import { Empty, ErrorText } from "../controls/index.ts";
import { severalRepos } from "../repos/repos.ts";
import type { State } from "../app/controller.ts";

/** Whether the project folder is in no repository and holds none: a folder of repositories is not one itself. */
export const notARepo = ({ status, repos }: Pick<State, "status" | "repos">): boolean => status === "nogit" && repos !== undefined && !severalRepos(repos);

/** What a desk tool window that needs git says in such a folder, with the way on. */
export function NotARepo() {
  return (
    <>
      <Empty title="This folder is not a git repository">Changes, worktrees and review need git. Files, the editor and Claude still work.</Empty>
      <div class="page">
        <MakeRepo />
      </div>
    </>
  );
}

/** What making the folder a repository gives, and what it does not do. */
export const makeRepoText =
  "Make it one to commit from here, give each session a branch and worktree of its own, and review a session's work before it is merged. Nothing is committed: its files become changes for your first commit.";

export function MakeRepo() {
  const app = useApp();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const once = useOneAtATime();
  const make = () =>
    once(async () => {
      const projectId = app.state.projectId;
      if (!projectId) return;
      setBusy(true);
      setError(undefined);
      try {
        await app.transport.call("vcs.init", { projectId, checkout: "" });
        await app.loadRepos(projectId);
        await app.refreshStatus();
        app.say("The project folder is now a git repository.");
      } catch (e) {
        setError(errorText(e, app.machine));
      } finally {
        setBusy(false);
      }
    });
  return (
    <>
      <p class="muted">{makeRepoText}</p>
      <OwnerButton onClick={() => void make()} busyLabel={busy ? "Creating..." : undefined} disabledReason={whyHostCannot(app, "gitInit")}>
        Create a git repository
      </OwnerButton>
      {error && <ErrorText as="p">{error}</ErrorText>}
    </>
  );
}
