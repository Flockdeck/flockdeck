// Review on the phone: diff, commit, push, pull, and the merge of a
// working tree's branch.
import { MakeRepo, notARepo } from "../../changes/MakeRepo.tsx";
import { errorText } from "../../app/errors.ts";
import { undoLastCommit } from "../../gitlog/branchops.ts";
import { Writers } from "../../changes/Writers.tsx";
import { SubjectHint } from "../../changes/SubjectHint.tsx";
import { Fragment } from "preact";
import { foldFrom } from "../../review/later.ts";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Change, DiffResult } from "../../../../proto/ts/proto.ts";
import { Loading, StatusError } from "../../app/bits.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button, Card, Checkbox, ErrorText, Placeholder } from "../../controls/index.ts";
import { ProjectPick } from "../files/ProjectPick.tsx";
import { MergeCard } from "../../review/merge/MergeCard.tsx";
import { eachAtOnce } from "../../app/viewreads.ts";
import { useChecks } from "../../review/use.ts";
import { BranchDiff } from "../../review/Review.tsx";
import "../../review/review.css";
import { changeMark, counts, diffLines, diffsToRead, namesChange } from "./diffLines.ts";
import { StaleBehind, behindText, landFirstText, orderOf, orderText, ownTrees, stateText, toMerge, toMergeText, treeName } from "../../trees/model.ts";
import { useCurrent, useStore } from "../../app/store.ts";
import { memo } from "../../app/memo.ts";
import { useTrees } from "../../trees/actions.ts";
import { NewWorktree } from "../../trees/NewWorktree.tsx";
import { checkCounts } from "../../review/model.ts";
import { aheadBehind, visible } from "../../app/text.ts";
import { baseOf, dirOf } from "../../files/paths.ts";
import { CommentsBar, CommentsProvider, LineComments, LineNumber, useCommenting } from "../../review/Comments.tsx";
import type { DiffLineAt } from "../../review/draftComments.ts";
import { PullModeNote } from "../../changes/PullModeNote.tsx";
import { OperationCard } from "../../changes/OperationCard.tsx";
import { StaleLock } from "../../changes/StaleLock.tsx";
import { commitBlocked, commitLabel, commitWay, noChangesText } from "../../changes/git.ts";
import { hunkActions } from "../../changes/diff.ts";
import { Hunks } from "./Hunks.tsx";
import { underWay } from "../../gitlog/ops.ts";
import { NoProject } from "../start/NoProject.tsx";
import { Opener, useOpen } from "../../app/open.ts";
import type { Tab } from "../../app/layout.ts";
import { Histories, type HistoryView } from "../files/Histories.tsx";
import { DiffNav } from "./DiffNav.tsx";
import { OwnerButton } from "../../app/owner.tsx";
import { RepoPicker } from "../../repos/RepoPicker.tsx";
import { PhoneAllChanges } from "./AllChanges.tsx";
import { folderKey } from "../../repos/repos.ts";

/** show: a changed file whose diff is open to start with. */
/** What a conflicted file says on the phone: what the conflict is, and where it is resolved. */
export const conflictRowText = (watchOnly: boolean): string =>
  watchOnly
    ? "Both sides changed this file, so it has a conflict. An Owner device can resolve it, or you can at the machine."
    : "Both sides changed this file, so it has a conflict. Resolve conflict keeps a side for each block; to edit by hand, open it on a larger screen."

export function Review(p: { onOpen: (path: string) => void; show?: string | undefined }) {
  const app = useApp();
  const { status, statusError, projectId, conn, repos } = useAppPick("status", "statusError", "projectId", "conn", "projects", "repos", "repo", "changesRepo", "checkout");
  // Kept here, so that the diff is still open on coming back from a view.
  const [diffOf, setDiffOf] = useState<string>();
  const [shown, setShown] = useState<HistoryView>();
  // The diffs wait for the status Review asks for, so that the one already
  // held and the fresh one do not each read every diff.
  const [fresh, setFresh] = useState(false);
  useEffect(() => app.showStatus(), [app]);
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    setFresh(false);
    void app.refreshStatus().then(() => current && setFresh(true));
    return () => {
      current = false;
    };
  }, [projectId, conn.status]);

  // A folder of repositories is not one itself; which it holds is read first.
  const noGit = notARepo({ status, repos });
  if (shown) {
    const back = shown.kind === "compareRef" ? "Back to the diff" : "Back to Review";
    return <Histories first={shown} back={back} onClose={() => setShown(undefined)} onOpenFile={p.onOpen} />;
  }
  // A conflicted file, from its row or a merge card, and a file too large for
  // the branch diff open here.
  const opener = (t: Tab) => (t.kind === "conflict" || t.kind === "compareRef" || t.kind === "compareBranches" ? setShown(t) : app.open(t));

  let body;
  if (!app.project) body = <NoProject />;
  else if (app.grouped()) body = <PhoneAllChanges key={projectId} onOpen={p.onOpen} />;
  else if (noGit)
    body = (
      <div class="page">
        <Placeholder>This folder is not a git repository. Review needs git; sessions and files still work.</Placeholder>
        <MakeRepo />
      </div>
    );
  else if (!status || status === "nogit") body = statusError ? <StatusError /> : <Loading text="Loading changes..." />;
  else body = <Changes key={`${projectId}\n${p.show ?? ""}`} fresh={fresh} onOpen={p.onOpen} show={p.show} />;
  return (
    <Opener.Provider value={opener}>
      <div class="phone-review">
        <ProjectPick />
        <RepoPicker />
        {typeof status === "object" && <ToMerge />}
        {typeof status === "object" && <StatusError />}
        {body}
        {typeof status === "object" && <Merges key={projectId} diffOf={diffOf} setDiffOf={setDiffOf} />}
      </div>
    </Opener.Provider>
  );
}

/** Where the merge cards start, for the line at the top that goes to them. */
const mergesId = "phone-merges";

/** At the top, how many branches wait to be merged further down, and the way there. */
function ToMerge() {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const forecast = useStore(app.forecast.store);
  // A watching device has no merge cards to go to.
  const n = !app.watchOnly && forecast.projectId === projectId && forecast.list ? toMerge(forecast.list).length : 0;
  if (n === 0) return null;
  const go = () => {
    const heading = document.getElementById(mergesId);
    heading?.scrollIntoView({ block: "start" });
    heading?.focus();
  };
  return (
    <div class="phone-summary">
      <Button variant="link" onClick={go}>
        {toMergeText(n)}
      </Button>
    </div>
  );
}

/** A merge card for each working tree with a branch of its own to merge. */
function Merges({ diffOf, setDiffOf }: { diffOf: string | undefined; setDiffOf: (checkout: string | undefined) => void }) {
  const app = useApp();
  const { projectId, sessions = [] } = useAppPick("projectId", "sessions", "conn");
  const [error, setError] = useState<string>();
  // A watching device may read the checks; listing worktrees is an owner's.
  const skip = app.watchOnly;
  const checks = useChecks("").value;
  // The window's worktrees, read again as a merge, or a worktree made or
  // removed, changes which branches are left to merge. The desk's actions
  // and dialogs, the same code.
  const read = useTrees(app, projectId, sessions, setError);
  const act = skip ? undefined : read.act;
  const trees = act ? ownTrees(act.list) : [];
  // A merged branch has nothing left to merge, but its worktree can be removed.
  const merging = act ? toMerge(act.list) : [];
  // Sent to a file of a branch's diff, as from its summary: that branch's diff opens, and focuses the file.
  const { focusReview } = useAppPick("focusReview");
  const focused = focusReview ? merging.find((w) => folderKey(w.path) === folderKey(focusReview)) : undefined;
  useEffect(() => {
    if (!focused) return;
    if (focusReview !== focused.path) app.store.set({ focusReview: focused.path });
    setDiffOf(focused.path);
  }, [focused?.path]);
  // The desk's count of the project's checks, quiet where it has none.
  const line = checks?.present && checks.checks.length > 0 ? checkCounts(checks) : undefined;
  return (
    <>
      {(line || trees.length > 0) && (
        <h2 class="phone-heading" id={mergesId} tabIndex={-1}>
          Checks and merge
        </h2>
      )}
      {line && (
        <div class="phone-summary">
          <b>Checks:</b> {line}
        </div>
      )}
      {merging.map((w) => (
        <Fragment key={w.path}>
          <MergeCard checkout={w.path} />
          {!skip && (
            <div class="phone-actions">
              <Button aria-expanded={diffOf === w.path} label={`${diffOf === w.path ? "Hide" : "Show"} the diff of ${visible(w.branch)}`} onClick={() => setDiffOf(diffOf === w.path ? undefined : w.path)}>
                {diffOf === w.path ? "Hide the diff" : "Show the diff"}
              </Button>
            </div>
          )}
          {/* The desk's branch diff: viewed marks, comments and undo alike. */}
          {diffOf === w.path && <BranchDiff checkout={w.path} />}
        </Fragment>
      ))}
      {act && <h2 class="phone-heading">Worktrees</h2>}
      {act && landFirstText(act.list, act.nameOf) && <p class="muted">{landFirstText(act.list, act.nameOf)}</p>}
      {act &&
        trees.map((w) => {
          const behind = behindText(w, act.projectBranch(w));
          const order = orderOf(act.list, w.path);
          return (
            <div key={w.path} class="phone-summary phone-tree">
              <b>{treeName(w)}</b>
              <span class="muted">{stateText(w)}</span>
              {behind && <span class={w.behind! >= StaleBehind ? "is-waiting" : "muted"}>{behind}</span>}
              {order && <span class={order.clean ? "muted" : "is-waiting"}>{orderText(order, act.nameOf, act.projectBranch(w))}</span>}
              <div class="phone-actions">
                {act.rebases(w) && (
                  <Button disabledReason={act.rebaseBlocked(w)} onClick={() => act.rebase(w)}>
                    Rebase onto {visible(act.onto(w))}
                  </Button>
                )}
                <Button variant="danger" disabledReason={act.removal(w).blocked} onClick={() => (setError(undefined), act.removal(w).run())}>
                  {act.removal(w).label}
                </Button>
              </div>
            </div>
          );
        })}
      {error && <ErrorText>{error}</ErrorText>}
      {act && <NewWorktree act={act} class="phone-actions phone-new-tree" />}
    </>
  );
}

// The diffs read at once, well within the requests the host lets a
// connection have in flight.
const diffsAtOnce = 8;

interface HeadHandlers {
  check(path: string, on: boolean): void;
  show(path: string): void;
}

/** A changed file's row, drawn again when what it says changes, not when another file is opened. */
const ChangeHead = memo(function ChangeHead(p: { path: string; name: string; dir?: string | undefined; line?: string | undefined; tone: string; checked: boolean; checkable: boolean; open: boolean; on: { current: HeadHandlers } }) {
  return (
    <div class="phone-change">
      {p.checkable && <Checkbox label={visible(p.path)} hideLabel checked={p.checked} onChange={(on) => p.on.current.check(p.path, on)} />}
      <button type="button" aria-expanded={p.open} onClick={() => p.on.current.show(p.path)}>
        <span class="phone-change-name">
          <b>
            {p.name}
            {p.dir !== undefined && <span class="phone-change-dir"> {p.dir}</span>}
          </b>
          <span class={p.tone}>{p.line}</span>
        </span>
      </button>
    </div>
  );
});

function Changes(p: { fresh: boolean; onOpen: (path: string) => void; show?: string | undefined }) {
  const app = useApp();
  const openTab = useOpen();
  const { status, sessions = [], pushRejected, unchecked, commitMessage, gitBusy, gitError, projectId, amending } = useAppPick("status", "sessions", "pushRejected", "unchecked", "commitMessage", "gitBusy", "gitError", "projectId", "checkout", "repos", "repo", "amending", "conn");
  // In a project folder that holds repositories, the one picked.
  const checkout = app.gitCheckout();
  const [shown, setShown] = useState<string | undefined>(p.show);
  // Large files whose lines were asked for: the others show their size until then.
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const unfold = (path: string) => setUnfolded((was) => (was.has(path) ? was : new Set(was).add(path)));
  const [diffs, setDiffs] = useState<Record<string, DiffResult>>({});
  // The file whose hunks are being staged, under its diff.
  const [staging, setStaging] = useState<string>();
  const s = typeof status === "object" ? status : undefined;

  // Each file's diff is read again only when it may have changed: over the
  // relay each read is a round trip. What its row said when it was read, and
  // the files written to since.
  const marks = useRef(new Map<string, string>());
  const stale = useRef(new Set<string>());
  useEffect(
    () =>
      app.transport.on("files.changed", (e) => {
        if (e.projectId !== projectId) return;
        for (const c of (typeof app.state.status === "object" ? app.state.status.changes : [])) if (e.paths.some((x) => namesChange(x, c.path))) stale.current.add(c.path);
      }),
    [projectId],
  );
  useEffect(() => {
    if (!s || !p.fresh) return;
    let current = true;
    const due = diffsToRead(s.changes, marks.current, stale.current);
    void (async () => {
      const read = new Map<string, DiffResult>();
      // Several at once: over the relay each is a round trip.
      await eachAtOnce(due, diffsAtOnce, async (c) => {
        if (!current) return;
        try {
          read.set(c.path, await app.transport.call("vcs.diff", { projectId: projectId!, checkout, path: c.path, staged: false }));
          marks.current.set(c.path, changeMark(c));
          stale.current.delete(c.path);
        } catch {
          // the row is shown without a count
        }
      });
      if (!current) return;
      // In the list's order, whichever came back first; a file no longer listed goes.
      for (const path of marks.current.keys()) if (!s.changes.some((c) => c.path === path)) marks.current.delete(path);
      setDiffs((was) => {
        const next = Object.fromEntries(s.changes.flatMap((c) => (read.has(c.path) ? [[c.path, read.get(c.path)!]] : was[c.path] ? [[c.path, was[c.path]!]] : [])));
        // Nothing read and nothing gone: the rows are not drawn again.
        return read.size === 0 && Object.keys(next).length === Object.keys(was).length ? was : next;
      });
    })();
    return () => {
      current = false;
    };
  }, [status, p.fresh]);
  // A name more than one changed file has, which the row tells apart by folder.
  const shared = useMemo(() => {
    const seen = new Map<string, number>();
    for (const name of (s?.changes ?? []).map((c) => visible(baseOf(c.path)))) seen.set(name, (seen.get(name) ?? 0) + 1);
    return new Set([...seen].filter(([, n]) => n > 1).map(([name]) => name));
  }, [status]);
  const lines = useMemo(
    () =>
      Object.fromEntries(
        Object.entries(diffs).map(([path, d]) => [path, diffLines(d.diff).map((l) => ({ ...l, at: l.line ? ({ path, side: l.side!, line: l.line, text: l.text } as DiffLineAt) : undefined }))]),
      ),
    [diffs],
  );
  // Next comment opens the file it is in, as the phone shows one file's lines at a time.
  const commenting = useCommenting(
    checkout,
    useMemo(() => Object.values(lines).flatMap((ls) => ls.flatMap((l) => (l.at ? [l.at] : []))), [lines]),
    // A comment's line is drawn, in a large file too.
    { reveal: (path) => (setShown(path), unfold(path)) },
  );

  if (!s) return null;
  const checked = s.changes.filter((c) => !unchecked.has(c.path));
  const way = commitWay(checked, app);
  const { branch } = s.checkout;
  const position = aheadBehind(s.checkout);
  const op = underWay(s);
  // A merge resolved to our side lists no file and is still committed.
  const committing = s.changes.length > 0 || (!!op && op !== "rebase" && op !== "bisect");
  const busy = (what: typeof gitBusy, label: string) => (gitBusy === what ? label : undefined);
  const other = (what: typeof gitBusy) => (app.whyReadOnly ?? (gitBusy && gitBusy !== what ? "Wait for git to finish" : undefined));

  const toggle = (path: string, on: boolean) => {
    const next = new Set(unchecked);
    if (on) next.delete(path);
    else next.add(path);
    app.store.set({ unchecked: next });
  };

  const on = useCurrent<HeadHandlers>({ check: toggle, show: (path) => setShown(shown === path ? undefined : path) });

  const touchedBy = (c: Change) => {
    const names = sessions.filter((x) => x.projectId === projectId && x.checkout === s.checkout.path && x.filesTouched?.includes(c.path)).map((x) => x.name);
    return names.length > 1 ? `edited by ${names.length} sessions` : names[0];
  };

  return (
    <CommentsProvider value={commenting}>
      <p class="muted">
        {visible(branch) || "Detached HEAD"}, {position}
      </p>
      {s.head && (
        <Button small variant="link" onClick={() => openTab({ kind: "compareBranches", checkout, ...(branch && { a: branch }) })}>
          Compare branches...
        </Button>
      )}
      <CommentsBar />
      {/* The way out of a merge that stopped, and on with a rebase, as on the desk. */}
      {s.staleLock && <StaleLock base={{ projectId: projectId!, checkout }} />}
      {op && op !== "bisect" && <OperationCard op={op} branch={visible(branch)} base={{ projectId: projectId!, checkout }} progress={s.progress} conflicts={s.changes.filter((c) => c.conflict).map((c) => c.path)} />}
      {s.changes.length === 0 && !committing && <Placeholder>{noChangesText(visible(branch))}</Placeholder>}
      {s.changes.map((c) => {
        const diff = diffs[c.path];
        const fileLines = lines[c.path];
        const note = [c.conflict ? "conflict" : "", touchedBy(c)].filter(Boolean).join(", ");
        const open = shown === c.path;
        return (
          <div key={c.path}>
            <ChangeHead
              path={c.path}
              name={visible(baseOf(c.path))}
              dir={shared.has(visible(baseOf(c.path))) ? visible(dirOf(c.path)) || "top folder" : undefined}
              line={note || (diff?.binary ? "binary" : fileLines && counts(fileLines))}
              tone={c.conflict ? "is-bad" : note ? "is-shared" : "muted"}
              checked={!unchecked.has(c.path)}
              checkable={!app.watchOnly}
              open={open}
              on={on}
            />
            {open && (
              <>
                {c.conflict && <p class="muted">{conflictRowText(app.watchOnly)}</p>}
                {fileLines && fileLines.length > foldFrom && !unfolded.has(c.path) ? (
                  <div class="review-cut">
                    <span class="muted">A large file: {fileLines.length.toLocaleString("en")} lines.</span>
                    <Button small variant="link" label={`Show the lines of ${visible(c.path)}`} onClick={() => unfold(c.path)}>
                      Show its lines
                    </Button>
                  </div>
                ) : (
                  <pre class="phone-diff">
                    {fileLines?.map((l, i) => (
                      <Fragment key={i}>
                        <div class={l.sign === "+" ? "is-added" : l.sign === "−" ? "is-removed" : l.sign === "@" ? "muted" : undefined} {...(l.sign === "@" && { "data-hunk": "", tabIndex: -1 })}>
                          {l.at && <LineNumber at={l.at} class="phone-diff-num" />}
                          {l.sign === "@" ? l.text : `${l.sign} ${l.text}`}
                        </div>
                        {l.at && <LineComments at={l.at} />}
                      </Fragment>
                    ))}
                    {fileLines?.length === 0 && !c.conflict && "No differences to show."}
                    {diff?.truncated && "\nDiff truncated."}
                  </pre>
                )}
                <DiffNav path={c.path} paths={s.changes.map((x) => x.path)} onFile={setShown} />
                {!app.watchOnly && (hunkActions(c, "unstaged").length > 0 || hunkActions(c, "staged").length > 0) && (
                  <Button variant="link" pressed={staging === c.path} onClick={() => setStaging(staging === c.path ? undefined : c.path)}>
                    Stage hunks
                  </Button>
                )}
                {staging === c.path && <Hunks change={c} checkout={checkout} />}
                {c.conflict && !app.watchOnly && <Button onClick={() => openTab({ kind: "conflict", path: c.path, checkout })}>Resolve conflict</Button>}
                <Button variant="link" onClick={() => p.onOpen(app.projectFile(checkout, c.path).path)}>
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
          <OwnerButton
            busyLabel={gitBusy === "pull" ? "Pulling..." : gitBusy === "push" ? "Pushing..." : undefined}
            onClick={() => void app.pullThenPush()}
          >
            Pull, then push
          </OwnerButton>
        </Card>
      )}
      {gitError && (
        <pre class="output is-bad" role="alert">
          {gitError}
        </pre>
      )}
      {!app.watchOnly && (
        <>
          {committing && (
            <textarea
              class="input"
              rows={1}
              aria-label="Commit message"
              placeholder="Commit message"
              value={commitMessage}
              onInput={(e) => app.store.set({ commitMessage: e.currentTarget.value })}
            />
          )}
          {committing && <SubjectHint message={commitMessage} />}
          {committing && <Writers folder={checkout} checked={checked.map((c) => c.path)} />}
          {app.buffers.dirty().length > 0 && <p class="muted">Unsaved edits are not committed.</p>}
          {way.note && <p class="muted">{way.note}</p>}
          <div class="phone-actions phone-git">
            <Button
              variant="primary"
              busyLabel={busy("commit", "Committing...")}
              disabledReason={other("commit") ?? commitBlocked(s, { checked: checked.length, amending: !!amending, message: commitMessage })}
              onClick={() => void app.commit(checked)}
            >
              {commitLabel(checked.length, !!amending, way.stagedParts)}
            </Button>
            {way.stagedParts && (
              <Button
                variant="link"
                disabledReason={other("commit") ?? commitBlocked(s, { checked: checked.length, amending: !!amending, message: commitMessage })}
                onClick={() => void app.commit(checked, true)}
              >
                {amending ? "Amend with whole files" : "Commit whole files"}
              </Button>
            )}
            {/* The desktop's Push dialog: what goes, and only force with lease after an amend or rebase. */}
            <Button busyLabel={busy("push", "Pushing...")} disabledReason={other("push")} onClick={() => app.store.set({ dialog: { kind: "push" } })}>
              Push...
            </Button>
            <Button busyLabel={busy("pull", "Pulling...")} disabledReason={other("pull")} onClick={() => void app.git("pull")}>
              Pull
            </Button>
            {/* The desk's Branches: switch, and the tags, to push or delete. */}
            <Button onClick={() => app.store.set({ dialog: { kind: "branches" } })}>Branches...</Button>
            {/* As on the desk: a commit made by mistake goes back, its changes and message kept. */}
            {s.head && (
              <Button
                disabledReason={op ? "Finish or abort the operation in progress first" : other("commit")}
                onClick={() =>
                  void undoLastCommit(app, { projectId: projectId!, checkout }, (commitMessage) => app.store.set({ commitMessage })).catch((e) => app.store.set({ gitError: errorText(e, app.machine) }))
                }
              >
                Undo last commit...
              </Button>
            )}
          </div>
          <PullModeNote class="muted phone-link-line" />
        </>
      )}
    </CommentsProvider>
  );
}

