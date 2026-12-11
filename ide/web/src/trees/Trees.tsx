// Worktrees and overlap.
import type { Worktree } from "../../../proto/ts/proto.ts";
import { Button, Card, Placeholder, ErrorText } from "../controls/index.ts";
import { Loading, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { checkoutName } from "../sessions/model.ts";
import { useTrees } from "./actions.ts";
import { NewWorktree } from "./NewWorktree.tsx";
import { StaleBehind, behindText, landFirst, orderOf, orderText, overlapText, shared, sharedFilesText, sharedText, sharedTitle, stateText } from "./model.ts";
import { visible } from "../app/text.ts";

export function Trees() {
  const app = useApp();
  const { projectId, sessions = [] } = useAppPick("projectId", "sessions", "conn", "projects");
  const action = useAction();
  const why = app.whyReadOnly;
  const menu = useMenu();

  // The worktrees and their forecast are the window's, read as they change.
  const trees = useTrees(app, projectId, sessions, (m) => action.setError(m));

  const overlaps = shared(sessions.filter((s) => s.projectId === projectId));
  if (app.watchOnly) return <Placeholder>This device can only watch.</Placeholder>;
  const { list, act } = trees;
  if (!list || !act) return trees.error ? <div class="page field-error">{trees.error}</div> : <Loading text="Loading worktrees..." />;
  const error = action.error ?? trees.error;
  const { nameOf, here, isBranch, projectBranch, onto, rebases, rebaseBlocked, removeBlocked, rebase, remove } = act;
  // What a row offers, for its buttons and its menu alike. A merged, clean
  // branch with nothing running in it is there to be removed, not opened.
  const opensSession = (w: Worktree) => !w.prunable && !(!w.main && w.merged && !w.dirty && here(w).length === 0);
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
    ...(isBranch(w) ? [{ label: "Remove...", danger: true, separated: true, disabled: !!removeBlocked(w), run: () => void remove(w) }] : []),
  ];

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
            const order = orderOf(list, w.path);
            const sharedFiles = sharedFilesText(overlaps, w.path);
            return (
              <tr key={w.path} onContextMenu={(e) => menu.open(e, rowItems(w))}>
                <td title={visible(w.path)}>{checkoutName({ checkout: w.path })}</td>
                <td>{visible(w.branch)}</td>
                <td title={here(w).map((s) => s.name).join(", ")}>{here(w).length}</td>
                <td>
                  {stateText(w)}
                  {behindText(w, projectBranch) && <div class={w.behind! >= StaleBehind ? "is-waiting" : undefined}>{behindText(w, projectBranch)}</div>}
                </td>
                <td class="is-waiting">
                  {sharedFiles && <div>{sharedFiles}</div>}
                  {mine.map((o) => (
                    <div key={o.a + o.b} title={o.files.join("\n")}>
                      {overlapText(o, w.path, nameOf)}
                    </div>
                  ))}
                </td>
                <td class={order?.clean === false ? "is-waiting" : undefined}>{orderText(order, nameOf, projectBranch)}</td>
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
                    <Button small variant="danger" disabledReason={removeBlocked(w)} onClick={() => void remove(w)}>
                      Remove
                    </Button>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <NewWorktree act={act} />
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </div>
  );
}
