// p-review and x-p-review-states: diff, commit, push, pull, and the merge of a
// working tree's branch.
import { useEffect, useState } from "preact/hooks";
import type { Change, DiffResult, Worktree } from "../../../../proto/ts/proto.ts";
import { Loading } from "../../app/bits.tsx";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button, Card, Checkbox, Placeholder } from "../../controls/index.ts";
import { ProjectPick } from "../files/ProjectPick.tsx";
import { MergeCard } from "../../review/merge/MergeCard.tsx";
import "../../review/review.css";
import { counts, diffLines } from "./diffLines.ts";

export function Review(p: { onOpen: (path: string) => void }) {
  const app = useApp();
  const { status, projectId, conn } = useAppState();
  useEffect(() => {
    if (conn.status === "connected") void app.refreshStatus();
  }, [projectId, conn.status]);

  let body;
  if (!app.project) body = <Placeholder>No project is open.</Placeholder>;
  else if (status === "nogitbinary") body = <Placeholder>git was not found on {app.machine}</Placeholder>;
  else if (status === "nogit") body = <Placeholder>This folder is not a git repository</Placeholder>;
  else if (!status) body = <Loading text="Loading changes..." />;
  else body = <Changes key={projectId} onOpen={p.onOpen} />;
  return (
    <div class="phone-review">
      <ProjectPick />
      {body}
      {typeof status === "object" && <Merges key={projectId} />}
    </div>
  );
}

/** A merge card for each working tree with a branch of its own to merge. */
function Merges() {
  const app = useApp();
  const { projectId, conn } = useAppState();
  const [trees, setTrees] = useState<Worktree[]>([]);
  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    app.transport.call("vcs.worktrees.list", { projectId: projectId! }).then(
      (r) => setTrees(r.worktrees.filter((w) => !w.main && !w.prunable && !w.merged)),
      () => setTrees([]),
    );
  }, [conn.status]);
  return (
    <>
      {trees.map((w) => (
        <MergeCard key={w.path} checkout={w.path} />
      ))}
    </>
  );
}

function Changes(p: { onOpen: (path: string) => void }) {
  const app = useApp();
  const { status, sessions = [], pushRejected, unchecked, commitMessage, gitBusy, gitError, projectId, checkout } = useAppState();
  const [shown, setShown] = useState<string>();
  const [diffs, setDiffs] = useState<Record<string, DiffResult>>({});
  const s = typeof status === "object" ? status : undefined;

  useEffect(() => {
    if (!s) return;
    let current = true;
    void (async () => {
      const next: Record<string, DiffResult> = {};
      for (const c of s.changes) {
        try {
          next[c.path] = await app.transport.call("vcs.diff", { projectId: projectId!, checkout, path: c.path, staged: false });
        } catch {
          // the row is shown without a count
        }
        if (!current) return;
      }
      setDiffs(next);
    })();
    return () => {
      current = false;
    };
  }, [status]);

  if (!s) return null;
  const checked = s.changes.filter((c) => !unchecked.has(c.path));
  const { ahead, behind, branch } = s.checkout;
  const position = [ahead ? `${ahead} ahead` : "", behind ? `${behind} behind` : ""].filter(Boolean).join(", ") || "up to date";
  const busy = (what: typeof gitBusy, label: string) => (gitBusy === what ? label : undefined);
  const other = (what: typeof gitBusy) => (app.readOnly ? "Not available while read only" : gitBusy && gitBusy !== what ? "Wait for git to finish" : undefined);

  const toggle = (path: string, on: boolean) => {
    const next = new Set(unchecked);
    if (on) next.delete(path);
    else next.add(path);
    app.store.set({ unchecked: next });
  };

  const touchedBy = (c: Change) => {
    const names = sessions.filter((x) => x.projectId === projectId && x.checkout === s.checkout.path && x.filesTouched?.includes(c.path)).map((x) => x.name);
    return names.length > 1 ? `edited by ${names.length} sessions` : names[0];
  };

  return (
    <>
      <p class="muted">
        {branch}, {position}
      </p>
      {s.changes.length === 0 && <Placeholder>Nothing to commit.</Placeholder>}
      {s.changes.map((c) => {
        const diff = diffs[c.path];
        const lines = diff ? diffLines(diff.diff) : undefined;
        const note = [c.conflict ? "conflict" : "", touchedBy(c)].filter(Boolean).join(", ");
        const open = shown === c.path;
        return (
          <div key={c.path}>
            <div class="phone-change">
              {!app.watchOnly && <Checkbox label={c.path} hideLabel checked={!unchecked.has(c.path)} onChange={(on) => toggle(c.path, on)} />}
              <button type="button" aria-expanded={open} onClick={() => setShown(open ? undefined : c.path)}>
                <span class="phone-change-name">
                  <b>{c.path.split("/").pop()}</b>
                  {note && <span class={c.conflict ? "is-bad" : "muted"}>{note}</span>}
                </span>
                <span class="muted">{diff?.binary ? "binary" : lines && counts(lines)}</span>
              </button>
            </div>
            {open && (
              <>
                <pre class="phone-diff">
                  {lines?.map((l, i) => (
                    <div key={i} class={l.sign === "+" ? "is-added" : l.sign === "−" ? "is-removed" : l.sign === "@" ? "muted" : undefined}>
                      {l.sign === "@" ? l.text : `${l.sign} ${l.text}`}
                    </div>
                  ))}
                  {lines?.length === 0 && "No differences to show."}
                  {diff?.truncated && "\nThe diff is cut short."}
                </pre>
                <Button variant="link" onClick={() => p.onOpen(c.path)}>
                  Open file
                </Button>
              </>
            )}
          </div>
        );
      })}
      {pushRejected && (
        <Card tone="error">
          <b role="alert">Push rejected</b>
          <pre class="output">{pushRejected}</pre>
          <Button
            disabledReason={app.readOnly ? "Not available while read only" : undefined}
            busyLabel={gitBusy === "pull" ? "Pulling..." : gitBusy === "push" ? "Pushing..." : undefined}
            onClick={() => void app.pullThenPush()}
          >
            Pull, then push
          </Button>
        </Card>
      )}
      {gitError && (
        <pre class="output is-bad" role="alert">
          {gitError}
        </pre>
      )}
      {!app.watchOnly && (
        <>
          {s.changes.length > 0 && (
            <textarea
              class="input"
              rows={3}
              aria-label="Commit message"
              placeholder="Commit message"
              value={commitMessage}
              onInput={(e) => app.store.set({ commitMessage: e.currentTarget.value })}
            />
          )}
          {app.buffers.dirty().length > 0 && <p class="muted">Unsaved edits are not committed.</p>}
          <div class="phone-actions">
            <Button
              variant="primary"
              busyLabel={busy("commit", "Committing...")}
              disabledReason={other("commit") ?? (checked.length === 0 ? "No file is checked" : !commitMessage.trim() ? "Write a commit message" : undefined)}
              onClick={() => void app.commit(checked)}
            >
              Commit
            </Button>
            <Button busyLabel={busy("push", "Pushing...")} disabledReason={other("push")} onClick={() => void app.git("push")}>
              Push
            </Button>
            <Button busyLabel={busy("pull", "Pulling...")} disabledReason={other("pull")} onClick={() => void app.git("pull")}>
              Pull
            </Button>
          </div>
        </>
      )}
    </>
  );
}
