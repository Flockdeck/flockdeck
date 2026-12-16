// The phone's Changes for every repository of a project folder that holds
// several: a group for each, as on the desk, with one commit message for
// them all and Pull and Push of each repository that has something to do.
import { Writers } from "../../changes/Writers.tsx";
import { SubjectHint } from "../../changes/SubjectHint.tsx";
import { useEffect, useState } from "preact/hooks";
import type { DiffResult } from "../../../../proto/ts/proto.ts";
import { Button, Checkbox, Placeholder } from "../../controls/index.ts";
import { useApp } from "../../app/ctx.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { errorText } from "../../app/errors.ts";
import { visible } from "../../app/text.ts";
import { baseOf } from "../../files/paths.ts";
import { diffLines } from "./diffLines.ts";
import { DiffNav } from "./DiffNav.tsx";
import { allActions, checkChange, commitAllBlocked, groupLine, useAllChanges } from "../../repos/AllChanges.tsx";
import { changeKey, commitAllLabel } from "../../repos/reads.ts";
import { repoFolder } from "../../repos/repos.ts";

export function PhoneAllChanges(p: { onOpen: (path: string) => void }) {
  const app = useApp();
  const x = useAllChanges(app);
  const actions = allActions(app);
  // The diff open, read when it is opened and again when its repository's
  // status is read again: by the change's key.
  const [shown, setShown] = useState<{ key: string; repo: string; path: string; diff?: DiffResult; error?: string }>();
  const root = app.project?.root ?? "";
  const readDiff = async (repo: string, path: string) => {
    const key = changeKey(repo, path);
    try {
      const diff = await app.transport.call("vcs.diff", { projectId: app.project!.id, checkout: repoFolder(root, repo), path, staged: false });
      setShown((now) => (now?.key === key ? { ...now, diff, error: undefined } : now));
    } catch (e) {
      // A diff shown already stays; one never read says why.
      setShown((now) => (now?.key === key && !now.diff ? { ...now, error: errorText(e, app.machine) } : now));
    }
  };
  const show = (repo: string, path: string) => {
    const key = changeKey(repo, path);
    if (shown?.key === key) return setShown(undefined);
    setShown({ key, repo, path });
    void readDiff(repo, path);
  };
  const shownStatus = shown ? x.repoStatus[shown.repo]?.status : undefined;
  useEffect(() => {
    if (shown?.diff && shownStatus?.changes.some((c) => c.path === shown.path)) void readDiff(shown.repo, shown.path);
  }, [shownStatus]);
  return (
    <>
      {x.order.map((r) => {
        const read = x.repoStatus[r.path];
        const open = !x.collapsedRepos.has(r.path);
        const changes = read?.status?.changes ?? [];
        return (
          <section key={r.path} class="repo-group" aria-label={visible(r.path)}>
            <button type="button" class="phone-change" aria-expanded={open} onClick={() => app.toggleRepo(r.path)}>
              <span class="phone-change-name">
                <b>{visible(r.path)}</b>
                <span class={read?.error ? "is-bad" : "muted"}>{groupLine(read)}</span>
              </span>
            </button>
            {open && read?.error && <pre class="output is-bad">{read.error}</pre>}
            {open && read?.status && changes.length === 0 && <Placeholder>No changes</Placeholder>}
            {open &&
              changes.map((c) => {
                const key = changeKey(r.path, c.path);
                const diff = shown?.key === key ? shown : undefined;
                return (
                  <div key={key}>
                    <div class="phone-change">
                      {!app.watchOnly && <Checkbox label={visible(c.path)} hideLabel checked={!x.unchecked.has(key)} onChange={(on) => checkChange(app, key, on)} />}
                      <button type="button" aria-expanded={!!diff} onClick={() => show(r.path, c.path)}>
                        <span class="phone-change-name">
                          <b>{visible(baseOf(c.path))}</b>
                          <span class={c.conflict ? "is-bad" : "muted"}>{c.conflict ? "conflict" : visible(c.path)}</span>
                        </span>
                      </button>
                    </div>
                    {diff && (
                      <>
                        <pre class="phone-diff">
                          {!diff.diff && (diff.error ? `The diff could not be read: ${diff.error}` : "Reading...")}
                          {diff.diff &&
                            diffLines(diff.diff.diff).map((l, i) => (
                              <div key={i} class={l.sign === "+" ? "is-added" : l.sign === "−" ? "is-removed" : l.sign === "@" ? "muted" : undefined} {...(l.sign === "@" && { "data-hunk": "", tabIndex: -1 })}>
                                {l.sign === "@" ? l.text : `${l.sign} ${l.text}`}
                              </div>
                            ))}
                        </pre>
                        <DiffNav path={c.path} paths={changes.map((x) => x.path)} onFile={(path) => show(r.path, path)} />
                        <Button variant="link" onClick={() => p.onOpen(key)}>
                          Open file
                        </Button>
                      </>
                    )}
                  </div>
                );
              })}
          </section>
        );
      })}
      {x.error && (
        <pre class="output is-bad" role="alert">
          {x.error}
        </pre>
      )}
      {!app.watchOnly && (
        <>
          <textarea
            class="input"
            rows={1}
            aria-label="Commit message"
            placeholder="Commit message"
            value={x.message}
            onInput={(e) => app.store.set({ commitMessage: e.currentTarget.value })}
          />
          <SubjectHint message={x.message} />
          <Writers folder={app.state.checkout} checked={x.checked.map((c) => c.key)} />
          <div class="phone-actions phone-git">
            <Button
              variant="primary"
              busyLabel={x.busy === "commit" ? "Committing..." : undefined}
              disabledReason={commitAllBlocked(x.checked, x.message)}
              onClick={() => void app.commitAll(x.checked)}
            >
              {commitAllLabel(x.checked)}
            </Button>
            <OwnerButton busyLabel={x.busy === "push" ? "Pushing..." : undefined} disabledReason={actions.blocked("push", "Nothing to push")} onClick={() => void app.gitAll("push")}>
              {actions.label("Push", "push")}
            </OwnerButton>
            <OwnerButton busyLabel={x.busy === "pull" ? "Pulling..." : undefined} disabledReason={actions.blocked("pull", "Nothing to pull")} onClick={() => void app.gitAll("pull")}>
              {actions.label("Pull", "pull")}
            </OwnerButton>
          </div>
        </>
      )}
    </>
  );
}
