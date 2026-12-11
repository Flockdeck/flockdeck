// Worktrees and overlap.
import { useState } from "preact/hooks";
import type { Overlap, Session, Worktree } from "../../../proto/ts/proto.ts";
import { Button, Card, Placeholder, ErrorText } from "../controls/index.ts";
import { Loading, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { useStore } from "../app/store.ts";
import { branchError, checkoutName } from "../sessions/model.ts";
import { StaleBehind, behindText, ignoredText, landFirst, orderText, shared, sharedText, sharedTitle, stateText, takenBranches } from "./model.ts";
import { baseOf } from "../files/ops.ts";
import { plural, visible } from "../app/text.ts";

export function Trees() {
  const app = useApp();
  const { projectId, sessions = [] } = useAppPick("projectId", "sessions", "conn", "projects");
  const [branch, setBranch] = useState("");
  const action = useAction();
  const why = app.whyReadOnly;
  const menu = useMenu();

  // The worktrees and their forecast are the window's, read as they change.
  const forecast = useStore(app.forecast.store);
  // A worktree is made on a new branch, so its name is checked against them all.
  const branches =
    useLoad(
      () => app.transport.call("vcs.branches", { projectId: projectId! }).then((r) => r.branches, () => []),
      [projectId],
      { skip: !projectId || app.watchOnly, follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && again())] },
    ).value ?? [];
  const again = () => app.forecast.load(projectId);

  const overlaps = shared(sessions.filter((s) => s.projectId === projectId));
  if (app.watchOnly) return <Placeholder>This device can only watch.</Placeholder>;
  const list = forecast.projectId === projectId ? forecast.list : undefined;
  if (!list) return forecast.error ? <div class="page field-error">{forecast.error}</div> : <Loading text="Loading worktrees..." />;
  const error = action.error ?? forecast.error;

  const here = (w: Worktree) => sessions.filter((s) => s.projectId === projectId && s.state !== "exited" && s.checkout === w.path);
  const nameOf = (path: string) => list.worktrees.find((w) => w.path === path)?.branch ?? path;
  const stale = list.worktrees.filter((w) => w.prunable);
  // The project folder's branch, which a worktree's branch is rebased onto.
  const projectBranch = list.worktrees.find((w) => w.main)?.branch ?? "";
  const onto = branches.includes(projectBranch) ? projectBranch : "";
  const rebases = (w: Worktree) => isBranch(w) && !w.merged && !!w.behind && !!onto;
  const rebaseBlocked = (w: Worktree) => why ?? (w.dirty ? "Commit or stash its changes first" : undefined);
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
    ...(rebases(w) ? [{ label: `Rebase onto ${visible(onto)}...`, disabled: !!rebaseBlocked(w), run: () => rebase(w) }] : []),
    copyItem("Copy path", w.path, (t) => app.say(t)),
    ...(isBranch(w) ? [{ label: "Remove...", danger: true, separated: true, disabled: !!(why ?? w.kept), run: () => void remove(w) }] : []),
  ];

  const create = async () => {
    await action.run(async () => {
      await app.transport.call("vcs.worktrees.create", { projectId: projectId!, branch });
      setBranch("");
    });
    await again();
  };

  const remove = async (w: Worktree) => {
    // Its tabs close with it, and unsaved text in them would go too.
    const unsaved = app.buffers.dirty().filter((b) => b.ref.projectId === projectId && b.ref.checkout === w.path);
    if (unsaved.length > 0) return action.setError(`Save or close ${unsaved.map((b) => baseOf(b.ref.path)).join(", ")} in ${checkoutName({ checkout: w.path })} first.`);
    // Removing deletes its ignored files too, which git cannot bring back.
    const ignored = await app.transport.call("vcs.worktrees.ignored", { projectId: projectId!, path: w.path }).then(
      (i) => ignoredText(i),
      () => "Its ignored files, which git does not keep, could not be counted.",
    );
    // A merged branch is done with: it goes with its folder unless kept.
    const withBranch = branches.includes(w.branch);
    const removeIt = (deleteBranch: boolean) => async () => {
      try {
        await app.transport.call("vcs.worktrees.remove", { projectId: projectId!, path: w.path, ...(deleteBranch ? { deleteBranch } : {}) });
      } finally {
        // The folder may be gone though the branch was kept: its tabs close
        // whenever the tree is no longer listed.
        const now = await app.transport.call("vcs.worktrees.list", { projectId: projectId! }).catch(() => undefined);
        if (now && !now.worktrees.some((x) => x.path === w.path)) app.checkoutRemoved(w.path);
        await again();
      }
    };
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${checkoutName({ checkout: w.path })}?`,
        text: withBranch
          ? `Deletes the folder ${w.path} and branch ${visible(w.branch)}, which is merged, so its commits stay.${ignored ? ` ${ignored}` : ""}`
          : `Deletes the folder ${w.path}.${ignored ? ` ${ignored}` : ""}`,
        action: withBranch ? "Remove with branch" : "Remove",
        busy: "Removing...",
        danger: true,
        run: removeIt(withBranch),
        ...(withBranch ? { other: { action: "Remove, keep branch", run: removeIt(false) } } : {}),
      },
    });
  };

  // A session running in the tree has its files moved under it, so that
  // takes a second confirmation.
  const rebase = (w: Worktree) => {
    const name = checkoutName({ checkout: w.path });
    // The sessions running in the tree now, not when the page last drew.
    const runningNow = () => (app.store.get().sessions ?? []).filter((s) => s.projectId === projectId && s.state !== "exited" && s.checkout === w.path);
    const running = runningNow();
    const go = async () => {
      const r = await app.transport.call("vcs.integrate", { projectId: projectId!, checkout: w.path, branch: onto, rebase: true });
      await again();
      app.say(r.conflicts?.length ? `The rebase of ${name} stopped on conflicts: resolve them in its Changes.` : `Rebased ${name} onto ${visible(onto)}.`);
    };
    const really = (running: Session[]) =>
      app.store.set({
        dialog: {
          kind: "confirm",
          title: `Rebase ${name} while ${running.length === 1 ? running[0]!.name : `${running.length} sessions`} ${running.length === 1 ? "is" : "are"} running?`,
          text: "The files in the worktree change under the running session, and an edit it is making may land on the new base or be refused. Pausing the session first is safer.",
          action: "Rebase anyway",
          busy: "Rebasing...",
          danger: true,
          run: go,
        },
      });
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Rebase ${name} onto ${visible(onto)}?`,
        text: `Replays the ${plural(w.ahead ?? 0, "commit")} of ${visible(w.branch)} on top of ${visible(onto)}, which is ${plural(w.behind ?? 0, "commit")} ahead of it. If they conflict, the rebase stops for you to resolve them.${running.length ? ` ${running.length === 1 ? "A session is" : `${running.length} sessions are`} running in it.` : ""}`,
        action: running.length ? "Continue..." : "Rebase",
        busy: "Rebasing...",
        // A session started after this dialog opened asks the second time too.
        run: async () => {
          const now = runningNow();
          if (now.length) really(now);
          else await go();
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
          await again();
        },
      },
    });

  const problem = branch ? branchError(branch, takenBranches(list.worktrees, branches)) : undefined;
  // What a row shares with another working tree.
  const overlapText = (o: Overlap, path: string) => {
    const other = visible(nameOf(o.a === path ? o.b : o.a));
    const files = o.conflicts ?? o.files;
    const what = files.length === 1 ? baseOf(files[0]!) : `${files.length} files`;
    return o.conflicts ? `will conflict with ${other} in ${what}` : `${what} shared with ${other}`;
  };
  const sharedIn = (path: string) => overlaps.find((s) => s.checkout === path)?.files.map(baseOf) ?? [];

  return (
    <div class="page worktrees">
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
      {list.order && list.order.length > 1 && landFirst(list.order).length > 0 && (
        <p class="muted">Can land first, breaking no other branch: {landFirst(list.order).map((p) => visible(nameOf(p))).join(", ")}.</p>
      )}
      <table class="table">
        <thead>
          <tr>
            <th>Worktree</th>
            <th>Branch</th>
            <th>Sessions</th>
            <th>State</th>
            <th>Overlap</th>
            <th>Merge</th>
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
                <td>{visible(w.branch)}</td>
                <td title={here(w).map((s) => s.name).join(", ")}>{here(w).length}</td>
                <td>
                  {stateText(w)}
                  {behindText(w, projectBranch) && <div class={w.behind! >= StaleBehind ? "is-waiting" : undefined}>{behindText(w, projectBranch)}</div>}
                </td>
                <td class="is-waiting">
                  {sharedIn(w.path).length > 0 && <div>{sharedIn(w.path).join(", ")} shared</div>}
                  {mine.map((o) => (
                    <div key={o.a + o.b} title={o.files.join("\n")}>
                      {overlapText(o, w.path)}
                    </div>
                  ))}
                </td>
                <td class={list.order?.find((o) => o.path === w.path)?.clean === false ? "is-waiting" : undefined}>
                  {orderText(
                    list.order?.find((o) => o.path === w.path),
                    nameOf,
                    projectBranch,
                  )}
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
                  {rebases(w) && (
                    <Button small disabledReason={rebaseBlocked(w)} onClick={() => rebase(w)}>
                      Rebase onto {visible(onto)}
                    </Button>
                  )}
                  {isBranch(w) && (
                    <Button small variant="danger" disabledReason={why ?? (w.kept ? `Kept: ${w.kept}` : undefined)} onClick={() => void remove(w)}>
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
          disabledReason={why ?? (action.busy ? "Creating..." : !branch ? "Name the branch" : problem)}
          onClick={() => void create()}
        >
          {action.busy ? "Creating..." : "Create worktree"}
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
