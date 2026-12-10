// Worktrees and overlap.
import { useEffect, useState } from "preact/hooks";
import type { Overlap, Worktree, WorktreeList } from "../../../proto/ts/proto.ts";
import { Button, Card, Placeholder, ErrorText } from "../controls/index.ts";
import { Loading, copyOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppState, useLatest } from "../app/ctx.ts";
import { branchError, checkoutName } from "../sessions/model.ts";
import { shared, sharedText, sharedTitle, stateText, takenBranches } from "./model.ts";
import { baseOf } from "../files/ops.ts";

export function Trees() {
  const app = useApp();
  const { projectId, sessions = [], conn, treeTick } = useAppState();
  const [list, setList] = useState<WorktreeList>();
  const [branches, setBranches] = useState<string[]>([]);
  const [branch, setBranch] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string>();
  const why = app.whyReadOnly;
  const menu = useMenu();

  const askList = useLatest();
  const read = async () => {
    if (!projectId || app.watchOnly) return;
    const wanted = askList();
    try {
      const found = await app.transport.call("vcs.worktrees.list", { projectId });
      // A worktree is made on a new branch, so its name is checked against them all.
      const names = await app.transport.call("vcs.branches", { projectId }).then((r) => r.branches, () => []);
      if (wanted()) {
        setList(found);
        setBranches(names);
      }
    } catch (e) {
      if (wanted()) setError((e as Error).message);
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
  // What a row offers, for its buttons and its menu alike. A merged, clean
  // branch with nothing running in it is there to be removed, not opened.
  const opensSession = (w: Worktree) => !w.prunable && !(!w.main && w.merged && !w.dirty && here(w).length === 0);
  const isBranch = (w: Worktree) => !w.main && !w.prunable;
  const openSession = (w: Worktree) => app.open({ kind: "newSession", checkout: w.main ? "" : w.path });
  const review = (w: Worktree) => (app.setCheckout(w.path), app.showReview(w.path));
  const changes = (w: Worktree) => (app.setCheckout(w.path), app.showTool("changes"));
  const rowItems = (w: Worktree): MenuItem[] => [
    ...(opensSession(w) ? [{ label: "Open session", disabled: !!why, run: () => openSession(w) }] : []),
    ...(isBranch(w)
      ? [
          { label: "Review", run: () => review(w) },
          { label: "Changes", run: () => changes(w) },
        ]
      : []),
    ...(w.prunable ? [] : [{ label: "Show git history", run: () => app.open({ kind: "gitLog", checkout: w.main ? "" : w.path }) }]),
    { label: "Copy path", separated: true, run: () => void copyOrSay(w.path, (t) => app.say(t)) },
    ...(isBranch(w) ? [{ label: "Remove...", danger: true, separated: true, disabled: !!(why ?? w.kept), run: () => remove(w) }] : []),
  ];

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

  const remove = (w: Worktree) => {
    // Its tabs close with it, and unsaved text in them would go too.
    const unsaved = app.buffers.dirty().filter((b) => b.ref.projectId === projectId && b.ref.checkout === w.path);
    if (unsaved.length > 0) return setError(`Save or close ${unsaved.map((b) => baseOf(b.ref.path)).join(", ")} in ${checkoutName({ checkout: w.path })} first.`);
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
          app.checkoutRemoved(w.path);
          await read();
        },
      },
    });
  };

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

  const problem = branch ? branchError(branch, takenBranches(list.worktrees, branches)) : undefined;
  // What a row shares with another working tree.
  const overlapText = (o: Overlap, path: string) => {
    const other = nameOf(o.a === path ? o.b : o.a);
    const files = o.conflicts ?? o.files;
    const what = files.length === 1 ? baseOf(files[0]!) : `${files.length} files`;
    return o.conflicts ? `will conflict with ${other} in ${what}` : `${what} shared with ${other}`;
  };
  const sharedIn = (path: string) => overlaps.find((s) => s.checkout === path)?.files.map(baseOf) ?? [];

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
      {menu.node}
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
              <tr key={w.path} onContextMenu={(e) => menu.open(e, rowItems(w))}>
                <td title={w.path}>{checkoutName({ checkout: w.path })}</td>
                <td>{w.branch}</td>
                <td title={here(w).map((s) => s.name).join(", ")}>{here(w).length}</td>
                <td>{stateText(w)}</td>
                <td class="is-waiting">
                  {sharedIn(w.path).length > 0 && <div>{sharedIn(w.path).join(", ")} shared</div>}
                  {mine.map((o) => (
                    <div key={o.a + o.b} title={o.files.join("\n")}>
                      {overlapText(o, w.path)}
                    </div>
                  ))}
                </td>
                <td class="table-actions">
                  {opensSession(w) && (
                    <Button small disabledReason={why} onClick={() => openSession(w)}>
                      Open session
                    </Button>
                  )}
                  {isBranch(w) && (
                    <>
                      <Button small onClick={() => review(w)}>
                        Review
                      </Button>
                      <Button small onClick={() => changes(w)}>
                        Changes
                      </Button>
                    </>
                  )}
                  {isBranch(w) && (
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
      <div class="actions">
        <input
          class="input"
          aria-label="New branch name"
          placeholder="New branch name"
          aria-invalid={problem ? true : undefined}
          value={branch}
          onInput={(e) => setBranch(e.currentTarget.value)}
        />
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
      {problem && <ErrorText>{problem}</ErrorText>}
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </div>
  );
}
