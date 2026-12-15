// One file's diff, side by side, with its hunk actions and review comments.
import { Fragment } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { DiffResult, HunkAction } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useOpen } from "../app/open.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { tabId, type Tab } from "../app/layout.ts";
import { isMac } from "../app/ctx.ts";
import { diffMove, focusAgainst, landedText, stepFrom } from "../review/keys.ts";
import { announce } from "../app/announce.tsx";
import { changedKeys, diffLine, hunkActions, lineKey, pickRange, pickedByHunk, revertKept, sideBySide, sidesOf, type Cell, type DiffSide, type Row } from "./diff.ts";
import { CommentsBar, CommentsProvider, LineComments, useCommenting } from "../review/Comments.tsx";
import type { DiffLineAt } from "../review/draftComments.ts";
import { Half, type Pick } from "./DiffRows.tsx";

import { shortId } from "../gitlog/model.ts";
import { plural, visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import { usableButton } from "../controls/opener.ts";
import { shelve } from "./Shelf.tsx";
import { errorText } from "../app/errors.ts";


const cellAt = (path: string, cell: Cell | undefined, sign: "-" | "+"): DiffLineAt | undefined =>
  cell && (sign === "+" || cell.changed) ? { path, side: sign === "+" ? "new" : "old", line: cell.line, text: cell.text } : undefined;

const rowLines = (path: string, rows: Row[]) => rows.flatMap((r) => [cellAt(path, r.left, "-"), cellAt(path, r.right, "+")].filter((x) => x !== undefined));

const hunkLabel: Record<HunkAction, string> = { stage: "Stage", unstage: "Unstage", revert: "Revert..." };
const hunkVerb: Record<HunkAction, string> = { stage: "Stage", unstage: "Unstage", revert: "Revert" };
/** The key that does each action on a focused hunk. */
const hunkKeyOf: Record<HunkAction, string> = { stage: "S", unstage: "U", revert: "R" };
const hunkKeys: Record<string, HunkAction> = { s: "stage", u: "unstage", r: "revert" };
const hunkDone: Record<HunkAction, string> = { stage: "Staged", unstage: "Unstaged", revert: "Reverted" };
// What is left on the side acted on, once a hunk action is done.
const hunkLeft: Record<HunkAction, (n: number) => string> = {
  stage: (n) => (n ? `${plural(n, "hunk")} left to stage.` : "Nothing is left to stage."),
  unstage: (n) => (n ? `${plural(n, "hunk")} still staged.` : "Nothing is left staged."),
  revert: (n) => (n ? `${plural(n, "unstaged hunk")} left.` : "No unstaged changes are left."),
};

/**
 * Where the focus goes once a hunk action has redrawn the diff. The hunk acted
 * on is usually gone, and its button with it, so the focus would fall to the
 * page: it goes to the hunk now in that place, or the last, or Open file.
 */
function focusAfterHunk(box: HTMLElement, n: number): void {
  const at = document.activeElement;
  if (at && at !== document.body && at.isConnected) return;
  const hunks = [...box.querySelectorAll(".diff-hunk")];
  const hunk = hunks[Math.min(n, hunks.length - 1)];
  (hunk?.querySelector<HTMLElement>(usableButton) ?? box.querySelector<HTMLElement>(`.crumbs ${usableButton}`))?.focus();
}

export function DiffTab({ tab }: { tab: Extract<Tab, { kind: "diff" }> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId, conn } = useAppPick("status", "repoStatus", "repo", "repos", "projectId", "conn");
  // In a folder of repositories, the status of the repository the diff is of.
  const status = app.statusOf(tab.checkout);
  const [diff, setDiff] = useState<DiffResult | { error: string }>();
  const [picked, setPicked] = useState<DiffSide>();
  // Changed lines picked for their hunk's action, until the diff changes.
  const [pickedLines, setPickedLines] = useState<ReadonlySet<string>>(new Set());
  // A commit's diff has no sides. An uncommitted one shows what is not staged,
  // or what is, as picked.
  const change = !tab.commit ? status?.changes.find((c) => c.path === tab.path) : undefined;
  const sides = change ? sidesOf(change) : [];
  const side = picked && sides.includes(picked) ? picked : sides[0];
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    const which = tab.commit ? { commit: tab.commit } : { staged: side === "staged", unstaged: side === "unstaged" };
    app.transport.call("vcs.diff", { projectId: projectId!, checkout: tab.checkout, path: tab.path, staged: false, ...which }).then(
      (r) => current && setDiff(r),
      (e: unknown) => current && setDiff({ error: errorText(e, app.machine) }),
    );
    return () => {
      current = false;
    };
    // A commit's diff does not change with the status.
  }, [tab.path, tab.checkout, tab.commit, tab.commit ? undefined : status, conn.status, side]);
  const text = diff && "diff" in diff && !diff.binary ? diff.diff : "";
  const rows = useMemo(() => sideBySide(text), [text]);
  useEffect(() => setPickedLines(new Set()), [text, side]);
  // The line a Shift click or Shift+Space picks from.
  const anchor = useRef<string>(undefined);
  // Comments are on the change under review, not on a commit.
  const lines = useMemo(() => (tab.commit ? [] : rowLines(tab.path, rows)), [rows, tab.commit]);
  const commenting = useCommenting(tab.checkout, lines);
  const box = useRef<HTMLDivElement>(null);
  // The hunk acted on, and the diff it was acted on in, until the diff after it is drawn.
  const acted = useRef<{ n: number; was: typeof diff; action: HunkAction; lines: number; side: DiffSide | undefined }>(undefined);
  // Every render, not on diff alone: a confirmation still open holds the focus
  // until it closes, and gives it back to a button that may be gone.
  useEffect(() => {
    const a = acted.current;
    if (!a || diff === a.was || !box.current || document.querySelector("[role=dialog]")) return;
    acted.current = undefined;
    focusAfterHunk(box.current, a.n);
    // What was done, and what is left of the side it was done on.
    const left = change && side === a.side ? rows.filter((r) => r.hunk !== undefined).length : 0;
    app.say(`${hunkDone[a.action]} ${a.lines > 0 ? plural(a.lines, "line") : "a hunk"} of ${visible(tab.path)}. ${hunkLeft[a.action](left)}`);
  });

  // Ctrl+F7 (Cmd+F7) and Shift with it go between the changes, and Alt+Down
  // and Alt+Up to the next or previous changed file, in this tab's place.
  const keys = (e: KeyboardEvent) => {
    if ((e.target as HTMLElement).closest("textarea, input, select")) return;
    // On a hunk reached with Ctrl+F7: S stages it, U unstages it, R reverts it (asking first).
    const hunkAt = (e.target as HTMLElement).dataset?.hunk;
    const byKey = hunkKeys[e.key.toLowerCase()];
    if (hunkAt !== undefined && byKey && !e.ctrlKey && !e.metaKey && !e.altKey && !app.readOnly && actions.includes(byKey)) {
      e.preventDefault();
      runHunk(byKey, Number(hunkAt));
      return;
    }
    // From a hunk or a line's sign, Down and Up go between the lines that can be picked.
    const move = diffMove(e, isMac(), canPick && !!(e.target as HTMLElement).closest(".diff-pick, .diff-hunk"));
    if (!move || !box.current) return;
    e.preventDefault();
    if (move.to === "line") {
      const to = stepFrom([...box.current.querySelectorAll<HTMLElement>(".diff-pick")], focusAgainst, move.step);
      to?.focus();
      to?.scrollIntoView?.({ block: "nearest" });
      return;
    }
    if (move.to === "change") {
      const hunks = [...box.current.querySelectorAll<HTMLElement>(".diff-hunk")];
      const to = stepFrom(hunks, focusAgainst, move.step);
      const said = landedText("change", to ? hunks.indexOf(to) : -1, move.step, hunks.length, visible(tab.path));
      // The end is shown as well as read out.
      if (!to) return app.say(said);
      announce(said);
      to.focus();
      to.scrollIntoView?.({ block: "start" });
      return;
    }
    const files = status?.changes ?? [];
    const next = files[files.findIndex((c) => c.path === tab.path) + move.step];
    if (tab.commit) return app.say("A commit's files are listed in Show commit.");
    const said = landedText("file", next ? files.indexOf(next) : -1, move.step, files.length, visible(next?.path ?? ""));
    if (!next) return app.say(said);
    announce(said);
    const was = app.state.layout;
    open(next.conflict ? { kind: "conflict", path: next.path, checkout: tab.checkout } : { kind: "diff", path: next.path, checkout: tab.checkout });
    // In this tab's place, so going through the files does not pile up tabs.
    if (app.state.layout !== was) app.closeIfOpen(tabId(tab));
  };

  if (!diff) return <Loading text="Opening..." />;
  if ("error" in diff) return <Banner tone="error" title="Cannot show the diff">{diff.error}</Banner>;
  if (diff.binary) return <div class="centre">This file is not text</div>;
  const actions = change && side ? hunkActions(change, side) : [];
  const byHunk = pickedByHunk(rows, pickedLines);
  const runHunk = (action: HunkAction, hunk: number) => {
    const some = byHunk[hunk] ?? [];
    const run = async () => {
      acted.current = { n: hunk, was: diff, action, lines: some.length, side };
      try {
        await app.transport.call("vcs.hunk", {
          projectId: projectId!,
          checkout: tab.checkout,
          path: tab.path,
          action,
          hunk,
          version: diff.version ?? "",
          ...(some.length > 0 ? { lines: some } : {}),
        });
      } catch (e) {
        // Not done: the next diff drawn is not said to be its result.
        acted.current = undefined;
        throw e;
      }
      await app.refreshStatus();
    };
    if (action !== "revert") return void app.attempt(run);
    app.store.set({
      dialog: {
        kind: "confirm",
        title: some.length > 0 ? `Revert ${plural(some.length, "picked line")}?` : "Revert these lines?",
        text: `Their unstaged changes are thrown away. ${revertKept}`,
        action: "Revert",
        busy: "Reverting...",
        danger: true,
        run,
      },
    });
  };
  const canPick = actions.length > 0 && !app.whyReadOnly;
  const pickOf = (cell: Cell | undefined, sign: "-" | "+"): Pick | undefined => {
    if (!canPick || !cell?.changed) return undefined;
    const key = lineKey(diffLine(sign, cell));
    return {
      on: pickedLines.has(key),
      toggle: (range) => {
        const from = anchor.current;
        anchor.current = key;
        setPickedLines((was) => {
          if (range) return pickRange(changedKeys(rows), was, from, key);
          const next = new Set(was);
          if (!next.delete(key)) next.add(key);
          return next;
        });
      },
    };
  };
  const where = tab.commit
    ? `Commit ${shortId(tab.commit)}. Left: before. Right: after.`
    : side === "staged"
      ? "Staged. Left: HEAD. Right: staged."
      : sides.includes("staged")
        ? "Not staged. Left: staged. Right: on disk."
        : "Uncommitted change. Left: HEAD. Right: on disk.";
  const lineAt = (cell: Cell | undefined, sign: "-" | "+") => (tab.commit ? undefined : cellAt(tab.path, cell, sign));
  let hunks = 0;
  const hunkCount = rows.filter((r) => r.hunk !== undefined).length;
  return (
    <CommentsProvider value={commenting}>
      <div class="diff" ref={box} onKeyDown={keys}>
        <div class="crumbs">
          <span title={visible(tab.path)}>{where}</span>
          <span class="grow" />
          {sides.length > 1 &&
            sides.map((s) => (
              <Button key={s} small variant="link" pressed={s === side} onClick={() => setPicked(s)}>
                {s === "staged" ? "Staged" : "Not staged"}
              </Button>
            ))}
          {tab.commit && (
            <Button small variant="link" onClick={() => open({ kind: "commit", checkout: tab.checkout, commit: tab.commit! })}>
              Show commit
            </Button>
          )}
          <Button small variant="link" onClick={() => open({ kind: "file", path: tab.path, checkout: tab.checkout })}>
            Open file
          </Button>
        </div>
        <CommentsBar />
        {rows.length === 0 && <Placeholder>No differences to show.</Placeholder>}
        <div class="diff-rows">
          {rows.map((r, i) => {
            if (r.hunk !== undefined) {
              const n = hunks++;
              return (
                <div
                  class="diff-hunk"
                  key={i}
                  tabIndex={-1}
                  data-hunk={n}
                  aria-keyshortcuts={actions.map((a) => hunkKeyOf[a]).join(" ")}
                  title={actions.length ? actions.map((a) => `${hunkKeyOf[a]}: ${hunkVerb[a]}`).join(", ") : undefined}
                >
                  <span class="grow">{r.hunk}</span>
                  {actions.map((a) => {
                    const some = byHunk[n]?.length ?? 0;
                    return (
                      <OwnerButton
                        key={a}
                        small
                        variant="link"
                        label={some > 0 ? `${hunkVerb[a]} ${plural(some, "picked line")} of hunk ${n + 1} of ${hunkCount}` : `${hunkVerb[a]} hunk ${n + 1} of ${hunkCount}`}
                        onClick={() => runHunk(a, n)}
                      >
                        {some > 0 ? `${hunkVerb[a]} ${plural(some, "line")}${a === "revert" ? "..." : ""}` : hunkLabel[a]}
                      </OwnerButton>
                    );
                  })}
                  {actions.includes("revert") && !(byHunk[n]?.length ?? 0) && (
                    <OwnerButton
                      small
                      variant="link"
                      label={`Shelve hunk ${n + 1} of ${hunkCount}`}
                      onClick={() => shelve(app, { projectId: projectId!, checkout: tab.checkout }, { path: tab.path, hunks: [{ hunk: n, version: diff.version ?? "" }] })}
                    >
                      Shelve...
                    </OwnerButton>
                  )}
                </div>
              );
            }
            const left = lineAt(r.left, "-");
            const right = lineAt(r.right, "+");
            return (
              <Fragment key={i}>
                <div class="diff-row">
                  <Half cell={r.left} sign="-" at={left} pick={pickOf(r.left, "-")} />
                  <Half cell={r.right} sign="+" at={right} pick={pickOf(r.right, "+")} />
                </div>
                {left && <LineComments at={left} />}
                {right && <LineComments at={right} />}
              </Fragment>
            );
          })}
        </div>
        {diff.truncated && <Placeholder>Diff truncated.</Placeholder>}
      </div>
    </CommentsProvider>
  );
}
