// Worktrees and overlap (d-trees).
import { useEffect, useState } from "preact/hooks";
import type { Overlap, Worktree, WorktreeList } from "../../../proto/ts/proto.ts";
import { Button, Card, Input, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import { branchError, checkoutName } from "../sessions/model.ts";
import { shared, sharedText, sharedTitle, stateText } from "./model.ts";

export function Trees() {
  const app = useApp();
  const { projectId, sessions = [], conn, treeTick } = useAppState();
  const [list, setList] = useState<WorktreeList>();
  const [branch, setBranch] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string>();
  const why = app.readOnly ? "Not available while read only" : undefined;

  const read = async () => {
    if (!projectId || app.watchOnly) return;
    try {
      setList(await app.transport.call("vcs.worktrees.list", { projectId }));
    } catch (e) {
      setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (conn.status !== "connected") return;
    void read();
    return app.transport.on("vcs.changed", (e) => e.projectId === projectId && void read());
  }, [projectId, conn.status, treeTick]);

  const overlaps = shared(sessions.filter((s) => s.projectId === projectId));
  if (app.watchOnly) return <Placeholder>This device can only watch.</Placeholder>;
  if (!list) return error ? <div class="page field-error">{error}</div> : <Loading text="Loading worktrees..." />;

  const here = (w: Worktree) => sessions.filter((s) => s.projectId === projectId && s.state !== "exited" && s.checkout === w.path);
  const nameOf = (path: string) => list.worktrees.find((w) => w.path === path)?.branch ?? path;
  const stale = list.worktrees.filter((w) => w.prunable);

  const create = async () => {
    setCreating(true);
    setError(undefined);
    try {
      await app.transport.call("vcs.worktrees.create", { projectId: projectId!, branch });
      setBranch("");
    } catch (e) {
      setError((e as Error).message);
    }
    setCreating(false);
    await read();
  };

  const remove = (w: Worktree) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${checkoutName({ checkout: w.path })}?`,
        text: `Deletes the folder ${w.path}. Branch ${w.branch} is merged and stays.`,
        action: "Remove",
        busy: "Removing...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.worktrees.remove", { projectId: projectId!, path: w.path });
          await read();
        },
      },
    });

  const prune = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Prune ${stale.length} stale ${stale.length === 1 ? "entry" : "entries"}?`,
        text: `Drops git's record of these missing folders: ${stale.map((w) => w.path).join(", ")}`,
        action: "Prune",
        busy: "Pruning...",
        run: async () => {
          await app.transport.call("vcs.worktrees.prune", { projectId: projectId! });
          await read();
        },
      },
    });

  const problem = branch ? branchError(branch, list.worktrees.map((w) => w.branch)) : undefined;
  const between = (o: Overlap) => `${nameOf(o.a)} and ${nameOf(o.b)}`;

  return (
    <div class="page">
      {overlaps.map((s) => (
        <Card tone="waiting" key={s.checkout}>
          <b>{sharedTitle(s)}</b>
          <span>{sharedText(s)}</span>
          <div class="actions">
            <Button small onClick={() => app.open({ kind: "diff", path: s.files[0]!, checkout: s.checkout === app.project?.root ? "" : s.checkout })}>
              Show the diff
            </Button>
            <Button small disabledReason={why} onClick={() => app.open({ kind: "newSession" })}>
              Give one its own worktree
            </Button>
          </div>
        </Card>
      ))}
      <h2 class="page-title">Worktrees</h2>
      <table class="table">
        <thead>
          <tr>
            <th>Worktree</th>
            <th>Branch</th>
            <th>Sessions</th>
            <th>State</th>
            <th>Overlap</th>
            <th>
              <span class="sr">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {list.worktrees.map((w) => {
            const mine = list.overlaps.filter((o) => o.a === w.path || o.b === w.path);
            return (
              <tr key={w.path}>
                <td title={w.path}>{checkoutName({ checkout: w.path })}</td>
                <td>{w.branch}</td>
                <td>{here(w).map((s) => s.name).join(", ") || "none"}</td>
                <td>{stateText(w)}</td>
                <td>
                  {mine.length === 0
                    ? "none"
                    : mine.map((o) => (
                        <div key={o.a + o.b} class={o.conflicts ? "is-bad" : undefined} title={o.files.join("\n")}>
                          {o.conflicts ? `${o.conflicts.length} conflicting` : `${o.files.length} shared`} with {nameOf(o.a === w.path ? o.b : o.a)}
                        </div>
                      ))}
                </td>
                <td class="table-actions">
                  {!w.prunable && (
                    <Button
                      small
                      disabledReason={why}
                      onClick={() => app.open({ kind: "newSession", checkout: w.main ? "" : w.path })}
                    >
                      Open session
                    </Button>
                  )}
                  {!w.main && !w.prunable && (
                    <>
                      <Button small onClick={() => (app.setCheckout(w.path), app.open({ kind: "review", checkout: w.path }))}>
                        Review
                      </Button>
                      <Button small onClick={() => (app.setCheckout(w.path), app.showTool("changes"))}>
                        Changes
                      </Button>
                    </>
                  )}
                  {!w.main && !w.prunable && (
                    <Button small variant="danger" disabledReason={why ?? (w.kept ? `Kept: ${w.kept}` : undefined)} onClick={() => remove(w)}>
                      Remove
                    </Button>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {list.overlaps.map((o) => (
        <p class="muted" key={o.a + o.b}>
          {between(o)}: {o.files.join(", ")}
          {o.conflicts && ` (would conflict: ${o.conflicts.join(", ")})`}
        </p>
      ))}
      <div class="actions">
        <Input label="New branch name" value={branch} onInput={setBranch} error={problem} />
        <Button
          disabledReason={why ?? (creating ? "Creating..." : !branch ? "Name the branch" : problem)}
          onClick={() => void create()}
        >
          {creating ? "Creating..." : "Create worktree"}
        </Button>
        {stale.length > 0 && (
          <Button disabledReason={why} onClick={prune}>
            Prune {stale.length} stale
          </Button>
        )}
      </div>
      {error && (
        <div class="field-error" role="alert">
          {error}
        </div>
      )}
    </div>
  );
}
