// Git across every repository of a project at once: one commit in each, or a
// fetch, pull or push of each in turn. Loaded when first used, as most
// windows never do either.
import type { Controller } from "../app/controller.ts";
import type { HostError } from "../net/transport.ts";
import type { GitAction } from "./git.ts";
import type { RepoChange } from "../repos/reads.ts";
import { plural, visible } from "../app/text.ts";
import { withDetail } from "../app/errors.ts";
import { repoFolder } from "../repos/repos.ts";
import { rememberMessage } from "./messages.ts";

/**
 * Commits checked changes of several repositories with the message being
 * written: one commit in each repository, as each repository's own.
 */
export async function commitAll(app: Controller, checked: readonly RepoChange[]): Promise<void> {
  const { projectId, commitMessage: message, gitBusy, repoStatus } = app.state;
  const root = app.project?.root;
  if (!projectId || !root || app.readOnly || gitBusy || checked.length === 0 || !message.trim()) return;
  app.store.set({ gitBusy: "commit", gitError: undefined });
  const failed: string[] = [];
  const done = new Set<string>();
  const committed: string[] = [];
  for (const repo of new Set(checked.map((c) => c.repo))) {
    const mine = checked.filter((c) => c.repo === repo);
    try {
      await app.transport.call("vcs.commit", {
        projectId,
        checkout: repoFolder(root, repo),
        paths: mine.flatMap(({ change: c }) => (c.from ? [c.from, c.path] : [c.path])),
        message,
        expectedHead: repoStatus[repo]?.status?.head || undefined,
      });
      mine.forEach((c) => done.add(c.key));
      committed.push(repo);
    } catch (e) {
      const err = e as HostError;
      failed.push(`${visible(repo)}: ${err.code === "conflict" ? "The branch moved since it was shown. Check the changes and commit again." : withDetail(err, app.machine)}`);
    }
    app.repoReads.actedOn(repo);
  }
  if (done.size > 0) rememberMessage(app.storage, projectId, message);
  const unchecked = new Set([...app.state.unchecked].filter((k) => !done.has(k)));
  // When some repositories took the commit, the error says so: the message stays for the rest.
  const said = committed.length > 0 ? [`Committed to ${committed.map(visible).join(", ")}.`] : [];
  app.store.set({ gitBusy: undefined, unchecked, ...(failed.length === 0 ? { commitMessage: "" } : { gitError: [...said, ...failed].join("\n") }) });
}

/** Fetches, pulls or pushes each repository reposTo names, one after another, and says which failed. */
export async function gitAll(app: Controller, what: GitAction): Promise<void> {
  const { projectId, gitBusy } = app.state;
  const root = app.project?.root;
  if (!projectId || !root || app.readOnly || gitBusy) return;
  const repos = app.reposTo(what);
  if (repos.length === 0) return;
  app.store.set({ gitBusy: what, gitError: undefined });
  const failed: string[] = [];
  for (const repo of repos) {
    try {
      await app.transport.call(`vcs.${what}`, { projectId, checkout: repoFolder(root, repo) });
    } catch (e) {
      failed.push(`${visible(repo)}: ${withDetail(e, app.machine)}`);
    }
    app.repoReads.actedOn(repo);
  }
  app.store.set({ gitBusy: undefined, gitError: failed.length > 0 ? failed.join("\n") : undefined });
  const n = repos.length - failed.length;
  if (n > 0) app.say(`${what === "fetch" ? "Fetched" : what === "pull" ? "Pulled" : "Pushed"} ${plural(n, "repository", "repositories")}.`);
}
