// One file's diff, side by side, with its hunk actions and review comments.
import { Fragment } from "preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { DiffResult, HunkAction } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useOpen } from "../app/open.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { diffLine, hunkActions, lineKey, pickedByHunk, revertKept, sideBySide, sidesOf, type Cell, type DiffSide, type Row } from "./diff.ts";
import { CommentsBar, CommentsProvider, LineComments, LineNumber, useCommenting } from "../review/Comments.tsx";
import type { DiffLineAt } from "../review/draftComments.ts";

import { shortId } from "../gitlog/model.ts";
import { plural } from "../app/text.ts";


const cellAt = (path: string, cell: Cell | undefined, sign: "-" | "+"): DiffLineAt | undefined =>
  cell && (sign === "+" || cell.changed) ? { path, side: sign === "+" ? "new" : "old", line: cell.line, text: cell.text } : undefined;

const rowLines = (path: string, rows: Row[]) => rows.flatMap((r) => [cellAt(path, r.left, "-"), cellAt(path, r.right, "+")].filter((x) => x !== undefined));

/** A changed line that can be picked for its hunk's action: whether it is, and how to change that. */
interface Pick {
  on: boolean;
  toggle: () => void;
}

function Half({ cell, sign, at, pick }: { cell: Cell | undefined; sign: "-" | "+"; at?: DiffLineAt; pick?: Pick }) {
  const kind = !cell ? " is-none" : !cell.changed ? "" : sign === "+" ? " is-added" : " is-removed";
  const mark = cell?.changed ? (sign === "+" ? "+" : "−") : "";
  return (
    <>
      {at ? <LineNumber at={at} class={"diff-num" + kind} /> : <span class={"diff-num" + kind}>{cell?.line}</span>}
      {pick && cell ? (
        <button
          type="button"
          class={"diff-sign diff-pick" + kind + (pick.on ? " is-on" : "")}
          aria-pressed={pick.on}
          aria-label={`${sign === "+" ? "Added" : "Removed"} line ${cell.line}`}
          title="Pick this line for the hunk's action"
          onClick={pick.toggle}
        >
          {pick.on ? "✓" : mark}
        </button>
      ) : (
        <span class={"diff-sign" + kind}>{mark}</span>
      )}
      <span class={"diff-text" + kind}>{cell?.text}</span>
    </>
  );
}

const hunkLabel: Record<HunkAction, string> = { stage: "Stage", unstage: "Unstage", revert: "Revert..." };
const hunkVerb: Record<HunkAction, string> = { stage: "Stage", unstage: "Unstage", revert: "Revert" };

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
  (hunk?.querySelector<HTMLElement>("button:not(:disabled)") ?? box.querySelector<HTMLElement>(".crumbs button:not(:disabled)"))?.focus();
}

export function DiffTab({ tab }: { tab: Extract<Tab, { kind: "diff" }> }) {
  const app = useApp();
  const open = useOpen();
  const { status, projectId, conn } = useAppPick("status", "projectId", "conn");
  const [diff, setDiff] = useState<DiffResult | { error: string }>();
  const [picked, setPicked] = useState<DiffSide>();
  // Changed lines picked for their hunk's action, until the diff changes.
  const [pickedLines, setPickedLines] = useState<ReadonlySet<string>>(new Set());
  // A commit's diff has no sides. An uncommitted one shows what is not staged,
  // or what is, as picked.
  const change = !tab.commit && typeof status === "object" ? status.changes.find((c) => c.path === tab.path) : undefined;
  const sides = change ? sidesOf(change) : [];
  const side = picked && sides.includes(picked) ? picked : sides[0];
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    const which = tab.commit ? { commit: tab.commit } : { staged: side === "staged", unstaged: side === "unstaged" };
    app.transport.call("vcs.diff", { projectId: projectId!, checkout: tab.checkout, path: tab.path, staged: false, ...which }).then(
      (r) => current && setDiff(r),
      (e: Error) => current && setDiff({ error: e.message }),
    );
    return () => {
      current = false;
    };
    // A commit's diff does not change with the status.
  }, [tab.path, tab.checkout, tab.commit, tab.commit ? undefined : status, conn.status, side]);
  const text = diff && "diff" in diff && !diff.binary ? diff.diff : "";
  const rows = useMemo(() => sideBySide(text), [text]);
  useEffect(() => setPickedLines(new Set()), [text, side]);
  // Comments are on the change under review, not on a commit.
  const lines = useMemo(() => (tab.commit ? [] : rowLines(tab.path, rows)), [rows, tab.commit]);
  const commenting = useCommenting(tab.checkout, lines);
  const box = useRef<HTMLDivElement>(null);
  // The hunk acted on, and the diff it was acted on in, until the diff after it is drawn.
  const acted = useRef<{ n: number; was: typeof diff }>(undefined);
  // Every render, not on diff alone: a confirmation still open holds the focus
  // until it closes, and gives it back to a button that may be gone.
  useEffect(() => {
    const a = acted.current;
    if (!a || diff === a.was || !box.current || document.querySelector("[role=dialog]")) return;
    acted.current = undefined;
    focusAfterHunk(box.current, a.n);
  });

  if (!diff) return <Loading text="Opening..." />;
  if ("error" in diff) return <Banner tone="error" title="Cannot show the diff">{diff.error}</Banner>;
  if (diff.binary) return <div class="centre">This file is not text</div>;
  const actions = change && side ? hunkActions(change, side) : [];
  const byHunk = pickedByHunk(rows, pickedLines);
  const runHunk = (action: HunkAction, hunk: number) => {
    const some = byHunk[hunk] ?? [];
    const run = async () => {
      acted.current = { n: hunk, was: diff };
      await app.transport.call("vcs.hunk", {
        projectId: projectId!,
        checkout: tab.checkout,
        path: tab.path,
        action,
        hunk,
        version: diff.version ?? "",
        ...(some.length > 0 ? { lines: some } : {}),
      });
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
      toggle: () =>
        setPickedLines((was) => {
          const next = new Set(was);
          if (!next.delete(key)) next.add(key);
          return next;
        }),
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
      <div class="diff" ref={box}>
        <div class="crumbs">
          <span title={tab.path}>{where}</span>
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
                <div class="diff-hunk" key={i}>
                  <span class="grow">{r.hunk}</span>
                  {actions.map((a) => {
                    const some = byHunk[n]?.length ?? 0;
                    return (
                      <Button
                        key={a}
                        small
                        variant="link"
                        label={some > 0 ? `${hunkVerb[a]} ${plural(some, "picked line")} of hunk ${n + 1} of ${hunkCount}` : `${hunkVerb[a]} hunk ${n + 1} of ${hunkCount}`}
                        disabledReason={app.whyReadOnly}
                        onClick={() => runHunk(a, n)}
                      >
                        {some > 0 ? `${hunkVerb[a]} ${plural(some, "line")}${a === "revert" ? "..." : ""}` : hunkLabel[a]}
                      </Button>
                    );
                  })}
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
