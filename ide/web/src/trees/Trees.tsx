// Worktrees and overlap.
import type { Worktree } from "../../../proto/ts/proto.ts";
import { Button, Card, Placeholder, ErrorText } from "../controls/index.ts";
import { Loading, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { useTrees } from "./actions.ts";
import { NewWorktree } from "./NewWorktree.tsx";
import { shared } from "./shared.ts";
import { StaleBehind, behindText, landFirstText, orderOf, orderText, overlapText, sharedFilesText, sharedText, sharedTitle, stateText, treeName } from "./model.ts";
import { visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { NotARepo, notARepo } from "../changes/MakeRepo.tsx";

/** Said while the project has no worktree but its own folder. */
export const firstWorktreeText = "A worktree is another folder of the project with its own branch, so a session can change files there without touching the ones you have open. Create one below, or choose New worktree when you start a session.";

export function Trees() {
  const app = useApp();
  const { projectId, status, repos } = useAppPick("projectId", "conn", "projects", "status", "repos");
  // This project's sessions only: one of another project changing redraws nothing here.
  const sessions = useSelect(app.store, (st) => (st.sessions ?? []).filter((s) => s.projectId === st.projectId));
  const action = useAction();
  const why = app.whyReadOnly;
  // The command box offers the menu of the worktree in hand, once they are read.
  const menu = useMenu();

  // The worktrees and their forecast are the window's, read as they change.
  const trees = useTrees(app, projectId, sessions, (m) => action.setError(m));

  const overlaps = shared(sessions);
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  // git's own refusal is no help: what the folder needs is said, with the way on.
  if (notARepo({ status, repos })) return <NotARepo />;
  const { list, act } = trees;
  if (!list || !act) return trees.error ? <div class="page"><ErrorText>{trees.error}</ErrorText></div> : <Loading text="Loading worktrees..." />;
  // A read that failed keeps the list it had: said quietly, since the rows
  // are still those last read.
  const error = action.error;
  const stale = trees.error;
  const { nameOf, here, isBranch, projectBranch, onto, checkoutOf, rebases, rebaseBlocked, rebase, removal } = act;
  // What a row offers, for its buttons and its menu alike. A merged, clean
  // branch with nothing running in it is there to be removed, not opened.
  const opensSession = (w: Worktree) => !w.prunable && !(!w.main && w.merged && !w.dirty && here(w).length === 0);
  const openSession = (w: Worktree) => app.open({ kind: "newSession", checkout: checkoutOf(w) });
  const review = (w: Worktree) => (app.setCheckout(w.path), app.showReview(w.path));
  const changes = (w: Worktree) => (app.setCheckout(w.path), app.showTool("changes"));
  menu.offer(() => {
    const w = list.worktrees.find((x) => x.path === menu.inHand());
    return w && { what: treeName(w), items: rowItems(w) };
  });
  const rowItems = (w: Worktree): MenuItem[] => [
    ...(opensSession(w) ? [{ label: "Open session", owner: true, disabled: !!why, run: () => openSession(w) }] : []),
    ...(isBranch(w)
      ? [
          { label: "Review", run: () => review(w) },
          { label: "Changes", run: () => changes(w) },
        ]
      : []),
    ...(w.prunable ? [] : [{ label: "Git log", run: () => app.open({ kind: "gitLog", checkout: checkoutOf(w) }) }]),
    ...(rebases(w) ? [{ label: `Rebase onto ${visible(onto(w))}...`, disabled: !!rebaseBlocked(w), run: () => rebase(w) }] : []),
    copyItem("Copy path", w.path, (t) => app.say(t)),
    ...(isBranch(w) ? [{ label: removal(w).label, danger: true, separated: true, disabled: !!removal(w).blocked, run: removal(w).run }] : []),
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
            <OwnerButton small onClick={() => app.open({ kind: "newSession" })}>
              Give one its own worktree
            </OwnerButton>
          </div>
        </Card>
      ))}
      {menu.node}
      <h2 class="page-title">Worktrees</h2>
      {/* Before the first one, what a worktree is and where one comes from. */}
      {list.worktrees.length <= 1 && <p class="muted">{firstWorktreeText}</p>}
      {landFirstText(list, nameOf) && <p class="muted">{landFirstText(list, nameOf)}</p>}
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
        <tbody onFocusIn={menu.hold}>
          {list.worktrees.map((w) => {
            const mine = list.overlaps.filter((o) => o.a === w.path || o.b === w.path);
            const order = orderOf(list, w.path);
            const sharedFiles = sharedFilesText(overlaps, w.path);
            return (
              <tr key={w.path} data-menu-key={w.path} onContextMenu={(e) => menu.open(e, rowItems(w))}>
                <td title={visible(w.path)}>{treeName(w)}</td>
                <td>{visible(w.branch)}</td>
                <td title={here(w).map((s) => s.name).join(", ")}>{here(w).length}</td>
                <td>
                  {stateText(w)}
                  {behindText(w, projectBranch(w)) && <div class={w.behind! >= StaleBehind ? "is-waiting" : undefined}>{behindText(w, projectBranch(w))}</div>}
                </td>
                <td class="is-waiting">
                  {sharedFiles && <div>{sharedFiles}</div>}
                  {mine.map((o) => (
                    <div key={o.a + o.b} title={o.files.join("\n")}>
                      {overlapText(o, w.path, nameOf)}
                    </div>
                  ))}
                </td>
                <td class={order?.clean === false ? "is-waiting" : undefined}>{orderText(order, nameOf, projectBranch(w))}</td>
                <td class="table-actions">
                  {opensSession(w) && (
                    <OwnerButton small onClick={() => openSession(w)}>
                      Open session
                    </OwnerButton>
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
                      Rebase onto {visible(onto(w))}
                    </Button>
                  )}
                  {isBranch(w) && (
                    <Button small variant="danger" disabledReason={removal(w).blocked} onClick={removal(w).run}>
                      {removal(w).label}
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
      {!error && stale && <p class="muted">Couldn't refresh the worktrees, so these are as last read: {stale}</p>}
    </div>
  );
}
