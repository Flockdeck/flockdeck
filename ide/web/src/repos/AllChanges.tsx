// Changes for every repository of a project folder that holds several, each
// in a group of its own, as JetBrains shows several version control roots.
// One message commits the checked files of each repository there; Fetch,
// Pull and Push act on each repository that has something to do.
import { Writers } from "../changes/Writers.tsx";
import { SubjectHint } from "../changes/SubjectHint.tsx";
import { useEffect, useRef } from "preact/hooks";
import type { ComponentChildren } from "preact";
import type { Change, Repo } from "../../../proto/ts/proto.ts";
import { Button, Checkbox, Placeholder } from "../controls/index.ts";
import { copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { aheadBehind, plural, visible } from "../app/text.ts";
import { refocus } from "../controls/opener.ts";
import { ChangeRow, type RowHandlers } from "../changes/Changes.tsx";
import { revertManyText } from "../changes/diff.ts";
import { recentByFirstLine, recentMessages } from "../changes/messages.ts";
import type { Controller } from "../app/controller.ts";
import { changeKey, commitAllLabel, repoChanges, type RepoChange, type RepoRead } from "./reads.ts";
import { repoFolder } from "./repos.ts";

// The rows a group draws; past it, the repository is shown on its own.
export const groupRows = 500;

/** Why Commit cannot be pressed for the checked changes of every repository, or undefined. */
export function commitAllBlocked(checked: readonly RepoChange[], message: string): string | undefined {
  if (checked.length === 0) return "No file is checked";
  if (!message.trim()) return "Write a commit message";
  return undefined;
}

/** What a group's header says of a repository: its branch and where it stands, or that it is being read. */
export function groupLine(read: RepoRead | undefined): string {
  const s = read?.status;
  if (!s) return read?.error ? "Could not be read" : "Reading...";
  const branch = visible(s.checkout.branch) || "Detached HEAD";
  return `${branch}, ${aheadBehind(s.checkout)}${s.changes.length ? `, ${plural(s.changes.length, "change")}` : ""}`;
}

/** The shared state of the grouped view, for the desk and the phone. */
export function useAllChanges(app: Controller) {
  const { repoStatus, collapsedRepos, unchecked, commitMessage, gitBusy, gitError, repos, repo, sessions = [] } = useAppPick(
    "repoStatus", "collapsedRepos", "unchecked", "commitMessage", "gitBusy", "gitError", "repos", "repo", "sessions", "projectId", "conn", "projects",
  );
  // Who edited each file, as the folder names it: sessions in the folder itself.
  const by = new Map<string, string[]>();
  const root = app.project?.root;
  for (const s of sessions) {
    if (s.projectId !== app.project?.id || s.checkout !== root) continue;
    for (const f of s.filesTouched ?? []) by.set(f, [...(by.get(f) ?? []), s.name]);
  }
  useEffect(() => app.showAllRepos(), [repos]);
  const order = app.repoReads.order();
  const all = repoChanges(order, repoStatus);
  const checked = all.filter((c) => !unchecked.has(c.key));
  return { order, repoStatus, collapsedRepos, unchecked, message: commitMessage, busy: gitBusy, error: gitError, all, checked, current: repo, by };
}

/** The repositories each git action would act on, and why it cannot now. */
export function allActions(app: Controller) {
  const busy = app.state.gitBusy;
  const blocked = (what: "fetch" | "pull" | "push", none: string) => app.whyReadOnly ?? (busy ? "Wait for git to finish" : app.reposTo(what).length === 0 ? none : undefined);
  const label = (verb: string, what: "pull" | "push") => {
    const n = app.reposTo(what).length;
    return n > 0 ? `${verb} ${plural(n, "repository", "repositories")}` : verb;
  };
  return { blocked, label };
}

export function AllChanges(p: { header: ComponentChildren }) {
  const app = useApp();
  const x = useAllChanges(app);
  // The command box offers the menu of the repository in hand.
  const menu = useMenu();
  menu.offer(() => {
    const repo = menu.inHand();
    return repo !== undefined && x.repoStatus[repo] ? { what: visible(repo), items: groupItems(app, repo) } : undefined;
  });
  const why = app.whyReadOnly;
  const recent = app.project ? recentMessages(app.storage, app.project.id) : [];
  const actions = allActions(app);
  const setMessage = (commitMessage: string) => app.store.set({ commitMessage });
  const commit = async () => {
    if (why || commitAllBlocked(x.checked, x.message)) return;
    await app.commitAll(x.checked);
    refocus(".commit textarea");
  };

  return (
    <>
      {p.header}
      <div class="tool-body changes-list" onFocusIn={menu.hold}>
        {menu.node}
        {x.order.map((r) => (
          <RepoGroup key={r.path} repo={r} read={x.repoStatus[r.path]} open={!x.collapsedRepos.has(r.path)} unchecked={x.unchecked} by={x.by} menu={menu} />
        ))}
      </div>
      <div class="tool-foot commit">
        <textarea
          class="input"
          rows={1}
          aria-label="Commit message"
          placeholder="Commit message"
          value={x.message}
          disabled={app.readOnly}
          onInput={(e) => setMessage(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void commit();
            }
          }}
        />
        <SubjectHint message={x.message} />
        <Writers folder={app.state.checkout} checked={x.checked.map((c) => c.key)} />
        <div class="commit-options">
          <button
            type="button"
            class="btn btn-link btn-small"
            aria-haspopup="menu" aria-expanded={menu.isOpen}
            disabled={app.readOnly || recent.length === 0}
            onClick={(e) => menu.open(e, recentByFirstLine(recent).map(([label, m]) => ({ label, run: () => setMessage(m) })))}
          >
            Recent messages
          </button>
        </div>
        {x.error && (
          <pre class="output is-bad" role="alert">
            {x.error}
          </pre>
        )}
        <div class="actions">
          <OwnerButton variant="primary" busyLabel={x.busy === "commit" ? "Committing..." : undefined} disabledReason={commitAllBlocked(x.checked, x.message)} onClick={() => void commit()}>
            {commitAllLabel(x.checked)}
          </OwnerButton>
        </div>
      </div>
      <div class="tool-foot changes-git">
        <span class="muted">{plural(x.order.length, "repository", "repositories")}</span>
        <div class="actions">
          <OwnerButton busyLabel={x.busy === "fetch" ? "Fetching..." : undefined} disabledReason={actions.blocked("fetch", "")} onClick={() => void app.gitAll("fetch")}>
            Fetch
          </OwnerButton>
          <OwnerButton busyLabel={x.busy === "pull" ? "Pulling..." : undefined} disabledReason={actions.blocked("pull", "Nothing to pull")} onClick={() => void app.gitAll("pull")}>
            {actions.label("Pull", "pull")}
          </OwnerButton>
          <OwnerButton busyLabel={x.busy === "push" ? "Pushing..." : undefined} disabledReason={actions.blocked("push", "Nothing to push")} onClick={() => void app.gitAll("push")}>
            {actions.label("Push", "push")}
          </OwnerButton>
        </div>
      </div>
    </>
  );
}

/** What can be done with a repository from its group. */
export const groupItems = (app: Controller, repo: string): MenuItem[] => {
  const checkout = repoFolder(app.project?.root ?? "", repo);
  return [
    { label: "Show only this repository", run: () => app.setChangesRepo(repo) },
    { label: "Git log", run: () => app.open({ kind: "gitLog", checkout }) },
    { label: "Review", run: () => app.showReview(checkout) },
    copyItem("Copy path", checkout, (t) => app.say(t)),
  ];
};

/** Checks or unchecks a changed file of the folder, by its key. */
export function checkChange(app: Controller, key: string, on: boolean): void {
  const next = new Set(app.state.unchecked);
  if (on) next.delete(key);
  else next.add(key);
  app.store.set({ unchecked: next });
}

function RepoGroup(p: { repo: Repo; read: RepoRead | undefined; open: boolean; unchecked: ReadonlySet<string>; by: ReadonlyMap<string, string[]>; menu: ReturnType<typeof useMenu> }) {
  const app = useApp();
  const { repo, read } = p;
  const path = repo.path;
  const checkout = repoFolder(app.project?.root ?? "", path);
  const changes = read?.status?.changes ?? [];
  const why = app.whyReadOnly;
  const keyOf = (c: Pick<Change, "path">) => changeKey(path, c.path);
  const checked = changes.filter((c) => !p.unchecked.has(keyOf(c)));
  const revert = (cs: Change[]) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        ...revertManyText(cs),
        run: async () => {
          await app.transport.call("vcs.revert", { projectId: app.project!.id, checkout, paths: cs.flatMap((c) => (c.from ? [c.from, c.path] : [c.path])) });
          app.repoReads.changed(path);
        },
      },
    });
  const on = useRef<RowHandlers>(undefined!);
  on.current = {
    menu: (e, c) =>
      p.menu.open(e, [
        { label: c.conflict ? "Resolve conflict" : "Show diff", run: () => app.open({ kind: c.conflict ? "conflict" : "diff", path: c.path, checkout }) },
        { label: "Open file", run: () => app.open({ kind: "file", path: c.path, checkout }) },
        { label: "Revert...", owner: true, disabled: !!why, danger: true, separated: true, run: () => revert([c]) },
        copyItem("Copy path", keyOf(c), (t) => app.say(t)),
      ]),
    check: (rel, yes) => checkChange(app, changeKey(path, rel), yes),
    open: (rel, conflict) => app.open({ kind: conflict ? "conflict" : "diff", path: rel, checkout }),
    unstage: (c) =>
      void app.attempt(async () => {
        await app.transport.call("vcs.unstage", { projectId: app.project!.id, checkout, paths: c.from ? [c.from, c.path] : [c.path] });
        app.repoReads.changed(path);
      }),
    revert: (c) => revert([c]),
  };
  const shown = changes.slice(0, groupRows);
  const all = changes.length > 0 && checked.length === changes.length;
  return (
    <section class="repo-group" aria-label={visible(path)} data-menu-key={path} onContextMenu={(e) => (e.preventDefault(), p.menu.open(e, groupItems(app, path)))}>
      <div class="repo-group-head">
        {changes.length > 0 && (
          <Checkbox
            label={`All changes in ${visible(path)}`}
            hideLabel
            checked={all}
            disabledReason={why}
            onChange={(yes) => {
              const next = new Set(app.state.unchecked);
              for (const c of changes) yes ? next.delete(keyOf(c)) : next.add(keyOf(c));
              app.store.set({ unchecked: next });
            }}
          />
        )}
        <button type="button" class="repo-group-name" aria-expanded={p.open} onClick={() => app.toggleRepo(path)}>
          <b>{visible(path)}</b>
        </button>
        <span class={read?.error ? "list-line is-bad" : "list-line"}>{groupLine(read)}</span>
        <button type="button" class="btn btn-link btn-small" aria-haspopup="menu" aria-label={`Actions for ${visible(path)}`} onClick={(e) => p.menu.open(e, groupItems(app, path))}>
          ...
        </button>
      </div>
      {p.open && read?.error && <pre class="output is-bad">{read.error}</pre>}
      {p.open && read?.status && changes.length === 0 && <Placeholder>No changes</Placeholder>}
      {p.open && shown.length > 0 && (
        <div role="list" aria-label={`Changed files in ${visible(path)}`}>
          {shown.map((c, i) => (
            <ChangeRow
              key={c.path}
              path={c.path}
              from={c.from}
              index={c.index}
              worktree={c.worktree}
              conflict={c.conflict}
              checked={!p.unchecked.has(keyOf(c))}
              by={c.conflict ? "" : (p.by.get(keyOf(c))?.join(", ") ?? "")}
              why={why}
              place={i + 1}
              of={changes.length}
              on={on}
            />
          ))}
        </div>
      )}
      {p.open && changes.length > shown.length && (
        <Button small variant="link" onClick={() => app.setChangesRepo(path)}>
          Show all {changes.length} changes of {visible(path)}
        </Button>
      )}
    </section>
  );
}
