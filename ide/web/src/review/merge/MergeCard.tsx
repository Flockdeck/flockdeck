// The merge card and its confirmation. The host
// says whether the branch may be merged, and merges only the commits shown.
import { Loading } from "../../app/bits.tsx";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { MergeState } from "../../../../proto/ts/proto.ts";
import { RemoteContext } from "../../devices/Remote.tsx";
import { Announce, Button, Card, ErrorText, Status } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useSelect } from "../../app/store.ts";
import { refocus } from "../../controls/opener.ts";
import { useOpen } from "../../app/open.ts";
import { conflictWarning, mergeChecksText, mergeFacts, selfMerge } from "../model.ts";
import { useChecks, useMergeSummary } from "../use.ts";
import { useOnScreen } from "../../app/onscreen.ts";
import { ConflictRegions } from "./Regions.tsx";
import { AskForChanges, AskToResolve } from "./AskForChanges.tsx";
import "../review.css";
import { nameList, plural, visible } from "../../app/text.ts";
import { shortId } from "../../gitlog/model.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { useTreesWith } from "../../trees/actions.ts";
import { setMembers, setOthers, setText } from "../../trees/model.ts";
import { MergeSet } from "./MergeSet.tsx";
import { isMergeKey } from "./keys.ts";
import { folderKey, sameCheckout } from "../../repos/repos.ts";
import { endInFolder } from "../../sessions/actions.ts";
import { isMac } from "../../app/ctx.ts";
import { errorText } from "../../app/errors.ts";
import { underWay } from "../../gitlog/ops.ts";
import { commitMerge } from "../../changes/OperationCard.tsx";

/** What a merge card reads out of its state: why it is blocked, or that it would conflict. */
export const mergeStateText = (blocked: string | undefined, warning: string | undefined): string =>
  [blocked && `Blocked: ${blocked}`, warning].filter(Boolean).join(". ");

/**
 * Whether what blocks the merge is in the project folder, where its branch is:
 * uncommitted changes, a merge under way, or a file git does not track that
 * the merge would replace. The rest (nothing to merge, a detached HEAD, the
 * project's own checkout) are of the branch itself.
 */
export const blockedInFolder = (m: Pick<MergeState, "blocked" | "commits" | "branch" | "into">): boolean => !!m.blocked && m.commits > 0 && !!m.branch && !!m.into && m.branch !== m.into;

/** What a card merges into what, "Merge fix into main"; a branch the host could not name is left out. */
export const mergeTitle = (m: Pick<MergeState, "branch" | "into">): string =>
  `Merge ${m.branch ? `${visible(m.branch)} ` : ""}into ${visible(m.into) || "the checked-out commit"}`;

/** Where a project keeps whether a merge removes its worktree after. */
export const removeAfterMergeKey = (projectId: string) => `flockdeck.removeAfterMerge.${projectId}`;



/** mergeKey: Ctrl+Enter anywhere on the page holding the card opens the merge's confirmation. */
export function MergeCard({ checkout, mergeKey }: { checkout: string; mergeKey?: boolean }) {
  const app = useApp();
  const open = useOpen();
  const { projectId, dialog } = useAppPick("projectId", "dialog", "conn", "width", "status");
  const card = useRef<HTMLDivElement>(null);
  // A card scrolled away, as on the phone's list of them, reads once shown.
  const away = !useOnScreen(card);
  const { value: merge, error, setError, again: read } = useMergeSummary(checkout, { paused: away });
  const checks = useChecks(checkout, { paused: away }).value;
  const [done, setDone] = useState<string>();
  // The files a merge from this card left in conflict in the project folder, each a way to resolve it.
  const [conflicted, setConflicted] = useState<string[]>([]);
  // The files of a merge aborted from this card: the session that made the branch can then resolve them in its worktree.
  const [aborted, setAborted] = useState<string[]>([]);
  // Merged from this card: what is left is the worktree and its sessions.
  const [merged, setMerged] = useState(false);
  // Once merged, the sessions still running in the folder are the next thing
  // to finish. Read as their ids, so other sessions' changes draw nothing.
  const runningIds = useSelect(app.store, (st) =>
    merged
      ? (st.sessions ?? [])
          .filter((s) => s.projectId === st.projectId && s.state !== "exited" && sameCheckout(s.checkout, checkout, app.project?.root ?? ""))
          .map((s) => s.id)
          .join("\n")
      : "",
  );
  // The rest of the worktree set this worktree is in, merged on their own.
  const others = useSelect(app.store, (st) => setOthers(st.sessions ?? [], checkout).join("\n"));
  const members = others ? setMembers(app.state.sessions ?? [], checkout) : [];
  const remote = useContext(RemoteContext);
  const at = { projectId: projectId!, checkout };
  const asked = useRef(false);
  // The window's worktrees, with no read of its own: only removal is wanted,
  // which reads the sessions as it asks, so the card is not drawn again for
  // each session's change.
  // The branch merged into is the one a rebase would go onto.
  const { act } = useTreesWith(app, projectId, [], setError, merge ? [merge.into] : []);
  // Once merged, the worktree's work is in the project's branch, and the
  // worktree and its branch are done with.
  const tree = act?.list.worktrees.find((w) => !w.main && folderKey(w.path) === folderKey(checkout));

  // The latest confirm, for the key.
  const confirming = useRef<(() => void) | undefined>(undefined);
  useEffect(() => {
    const page = mergeKey ? card.current?.closest<HTMLElement>(".page") : undefined;
    if (!page) return;
    const down = (e: KeyboardEvent) => {
      if (!isMergeKey(e, isMac()) || !confirming.current) return;
      e.preventDefault();
      confirming.current();
    };
    page.addEventListener("keydown", down);
    return () => page.removeEventListener("keydown", down);
  }, [mergeKey, !!merge]);

  // The dialog hands focus back to the Merge button, which a merge disables.
  useEffect(() => {
    if (dialog || !asked.current) return;
    asked.current = false;
    refocus(card.current);
  }, [dialog]);

  // Merging is the Owner's.
  if (app.watchOnly) return null;
  if (!merge) return error ? <ErrorText>{error}</ErrorText> : <Loading text="Loading..." />;
  if (selfMerge(merge)) return null;
  const warning = conflictWarning(merge);
  // Of the files the merge left in conflict, those still in conflict, as the project folder's status says.
  const folder = conflicted.length > 0 ? app.statusOf("") : undefined;
  const merging = !!folder && underWay(folder) === "merge";
  const left = merging ? conflicted.filter((path) => folder!.changes.some((c) => c.conflict && c.path === path)) : [];
  // A worktree's own branch can go with its folder once merged, as the project chose last time.
  const removable = act && tree && !tree.main ? tree : undefined;
  const removeKey = removeAfterMergeKey(projectId ?? "");

  // A merge left these in conflict in the project folder: they are listed, and the first opens.
  const showConflicts = (paths: string[]) => {
    setConflicted(paths);
    setAborted([]);
    app.setCheckout("");
    // The list keeps to the folder's status, which says which are still in conflict.
    void app.refreshStatus();
    open({ kind: "conflict", path: paths[0]!, checkout: "" });
  };

  // The project folder is put back as it was before the merge.
  const abort = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: "Abort the merge?",
        text: `Puts ${visible(merge.into) || "the project folder"} back as it was before the merge. Resolutions made so far are lost.`,
        action: "Abort merge",
        busy: "Aborting...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.abort", { projectId: projectId!, checkout: "" });
          setAborted(conflicted);
          setConflicted([]);
          setDone("The merge was aborted.");
          await Promise.all([app.refreshStatus(), read()]);
        },
      },
    });

  const confirm = () => {
    const shown = merge;
    asked.current = true;
    // A helper that has finished still has its process open in the folder,
    // which keeps the worktree: removing it after the merge ends those first.
    // One still working, or waiting on an answer, is left to end by hand.
    const inFolder = (app.state.sessions ?? []).filter((s) => s.projectId === projectId && s.state !== "exited" && sameCheckout(s.checkout, checkout, app.project?.root ?? ""));
    const ending = removable && inFolder.every((s) => s.state === "idle" || s.state === "finished") ? inFolder : [];
    const run = (fastForward: boolean) => async (removeAfter?: boolean) => {
      if (removable) {
        if (removeAfter) app.storage.setItem(removeKey, "1");
        else app.storage.removeItem(removeKey);
      }
      let result;
      try {
        result = await app.transport.call("vcs.merge", { ...at, commit: shown.commit, intoCommit: shown.intoCommit, ...(fastForward && { fastForward }) });
      } catch (e) {
        // A refusal means what was shown is old: the dialog closes, so
        // that merging is asked again about what is there now.
        await read();
        setError(errorText(e, app.machine));
        return;
      }
      await read();
      if (result.conflicts?.length) {
        setDone(`The merge has ${plural(result.conflicts.length, "conflicting file")}. Resolve ${result.conflicts.length === 1 ? "it" : "them"} in the project folder, then commit.`);
        showConflicts(result.conflicts.map((c) => c.path));
      } else {
        const merged = fastForward ? `${visible(shown.into)} fast-forwarded to ${shortId(result.commit!)}.` : `Merged as ${shortId(result.commit!)}.`;
        setDone(merged);
        setMerged(true);
        // The merge is done whatever the removal does: a removal that fails
        // is said here with it, and the dialog does not offer the merge again.
        if (removeAfter && removable) await Promise.allSettled(ending.map((s) => app.transport.call("sessions.end", { id: s.id })));
        if (removeAfter && removable) await act!.removeAfterMerge(removable).catch((e: unknown) => setDone(`${merged} The worktree was not removed. ${errorText(e, app.machine)}.`));
      }
    };
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Merge ${visible(shown.branch)} into ${visible(shown.into)}?`,
        text: "",
        facts: mergeFacts(shown, remote ? `this device, on ${app.machine}` : "this machine", checks),
        note: warning && `${warning}. The conflicts are left in the project folder to resolve.`,
        ...(removable && {
          check: {
            label: ending.length ? `End ${nameList(ending.map((s) => visible(s.name)))}, then remove the worktree and its branch after merging` : "Remove the worktree and its branch after merging",
            on: app.storage.getItem(removeKey) === "1",
          },
        }),
        action: "Merge",
        busy: "Merging...",
        run: run(false),
        ...(shown.fastForward && { other: { action: "Fast-forward", run: run(true) } }),
      },
    });
  };

  confirming.current = merge.blocked || app.whyReadOnly ? undefined : confirm;
  const ids = runningIds ? runningIds.split("\n") : [];
  const running = (app.state.sessions ?? []).filter((s) => ids.includes(s.id));
  return (
    <Card>
      <div class="merge-card" ref={card} tabIndex={-1}>
        {/* What merges into what: on the phone, cards of several branches are listed together. */}
        <b>{mergeTitle(merge)}</b>
        {/* The desk has these in the Confirm merge tab. */}
        {app.state.width === "phone" && (
          <span class="muted">
            Commits {merge.commits}, files {merge.files}, +{merge.added} −{merge.removed}
          </span>
        )}
        {others && <span class="muted">{setText(others.split("\n"))}</span>}
        {members.length > 1 && !done && <MergeSet
            projectId={projectId!}
            members={members}
            done={(m) => {
              setDone(m.text);
              if (m.conflicts?.length) showConflicts(m.conflicts);
              void read();
            }}
          />}
        {checks && <span class="muted">Checks: {mergeChecksText(checks, merge.commit)}</span>}
        {/* After a merge there is nothing left to merge, which is no news. */}
        {merge.blocked && !done && <span>Blocked: {merge.blocked}</span>}
        {/* A merge that becomes blocked, or that would now conflict, is read out as it changes. */}
        <Announce text={done ? "" : mergeStateText(merge.blocked, warning)} />
        {warning && <ErrorText as="span">{warning}</ErrorText>}
        {warning && !done && <ConflictRegions merge={merge} />}
        <Status as="span" text={done} />
        {left.length > 0 && (
          <ul class="merge-conflicts" aria-label="Conflicting files">
            {left.map((path) => (
              <li key={path}>
                <span class="grow ellipsis">{visible(path)}</span>
                <Button small variant="link" label={`Open ${visible(path)}`} onClick={() => open({ kind: "conflict", path, checkout: "" })}>
                  Open
                </Button>
              </li>
            ))}
          </ul>
        )}
        {conflicted.length > 0 && left.length === 0 && <Status as="span" text={merging ? "No conflicts are left: commit the merge to finish it." : `The merge is no longer under way in ${visible(merge.into)}.`} />}
        {error && <ErrorText as="span">{error}</ErrorText>}
        <div class="actions">
          <OwnerButton variant={merged ? undefined : "primary"} label={`${mergeTitle(merge)}...`} disabledReason={merge.blocked} onClick={confirm}>
            Merge...
          </OwnerButton>
          {/* What blocks it is in the project folder: its changes are where to deal with it. */}
          {blockedInFolder(merge) && !done && (
            <Button
              onClick={() => {
                app.setCheckout("");
                app.showTool("changes", false);
              }}
            >
              Show changes in {visible(merge.into)}
            </Button>
          )}
          {/* A merge that would conflict can be rebased first, so the conflicts are resolved in the worktree, not the project folder. */}
          {warning && !done && act && tree && act.rebases(tree) && (
            <OwnerButton hint="Resolve the conflicts in the worktree, so the project folder is not left mid-merge" disabledReason={act.rebaseBlocked(tree)} onClick={() => act.rebase(tree)}>
              Rebase onto {visible(act.onto(tree))}...
            </OwnerButton>
          )}
          {/* The session that made the branch can resolve the conflicts in its own worktree. */}
          {/* Not while a merge is stopped in the project folder: the session resolves them in its worktree, once that merge is aborted. */}
          {((warning && !done) || aborted.length > 0) && <AskToResolve checkout={checkout} into={merge.into} files={merge.conflicts?.length ? merge.conflicts : aborted} />}
          {/* A merge left mid-way: its way on once resolved, and its way out. */}
          {merging && left.length === 0 && (
            <OwnerButton
              variant="primary"
              onClick={async () => {
                if (!(await commitMerge(app, ""))) return;
                setConflicted([]);
                setDone("The merge is committed.");
                setMerged(true);
              }}
            >
              Commit merge
            </OwnerButton>
          )}
          {merging && (
            <OwnerButton variant="danger" onClick={abort}>
              Abort merge...
            </OwnerButton>
          )}
          {!done && <AskForChanges checkout={checkout} />}
          {running.length > 0 && (
            <OwnerButton label={running.length === 1 ? `End session ${running[0]!.name}` : undefined} onClick={() => endInFolder(app, running)}>
              {running.length === 1 ? "End session..." : `End ${plural(running.length, "session")}...`}
            </OwnerButton>
          )}
          {act && tree && (tree.merged || merged) && (
            // Merged here, the list read before says it is not merged yet: removing reads it again.
            <OwnerButton disabledReason={merged ? app.whyReadOnly : act.removeBlocked(tree)} onClick={() => void act.remove(tree)}>
              Remove worktree...
            </OwnerButton>
          )}
          {/* Work that is not wanted goes without merging. */}
          {act && tree && !merged && !tree.merged && act.discards(tree) && (
            <OwnerButton variant="danger" onClick={() => void act.discard(tree)}>
              Discard work...
            </OwnerButton>
          )}
        </div>
        {app.state.width === "phone" && <span class="muted">You confirm the exact commit before it merges.</span>}
      </div>
    </Card>
  );
}
