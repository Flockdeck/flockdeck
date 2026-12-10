// The changed files, commit, push, pull and fetch, and the side by side diff.
// Review opens in a tab of its own.
import { Fragment } from "preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import type { Change, DiffResult } from "../../../proto/ts/proto.ts";
import { Banner, Button, Card, Checkbox, Placeholder } from "../controls/index.ts";
import { Loading, StatusError, ToolHeader, copyOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { refocus } from "../app/dockfocus.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { canUnstage, revertText, sideBySide, type Cell, type Row } from "./diff.ts";
import { CommentsBar, CommentsProvider, LineComments, LineNumber, useCommenting } from "../review/Comments.tsx";
import type { DiffLineAt } from "../review/draftComments.ts";

import { shared } from "../trees/model.ts";
import { checkoutName } from "../sessions/model.ts";
import { aheadBehind, plural } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";

export function ChangesTool() {
  const app = useApp();
  const { status, statusError, projectId, checkout, sessions = [], pushRejected, unchecked: off, commitMessage: message, gitBusy: busy, gitError: error } = useAppState();
  const setMessage = (commitMessage: string) => app.store.set({ commitMessage });
  const setOff = (unchecked: ReadonlySet<string>) => app.store.set({ unchecked });
  const menu = useMenu();

  useEffect(() => {
    void app.refreshStatus();
  }, [projectId, checkout]);

  const header = <ToolHeader title="Changes" />;
  if (!app.project) return header;
  if (status === "nogit") {
    return (
      <>
        {header}
        <div class="empty">
          <b>This folder is not a git repository</b>
          <p class="muted">Changes, worktrees and review need git. Files, the editor and Claude still work.</p>
        </div>
      </>
    );
  }
  if (!status) {
    return (
      <>
        {header}
        {statusError ? <StatusError /> : <Loading text="Loading changes..." />}
      </>
    );
  }

  const base = { projectId: app.project.id, checkout };
  const changes = status.changes;
  const checked = changes.filter((c) => !off.has(c.path));
  const why = app.whyReadOnly;

  const unsaved = checked.filter((c) => {
    const b = app.buffers.get(fileKey({ ...base, path: c.path }));
    return b && isDirty(b);
  });

  const commit = async () => {
    if (why) return;
    await app.commit(checked);
    // The button is disabled once the message is cleared.
    refocus(".commit textarea");
  };

  const revert = (c: Change) => {
    app.store.set({
      dialog: {
        kind: "confirm",
        ...revertText(c),
        run: async () => {
          await app.transport.call("vcs.revert", { ...base, paths: c.from ? [c.from, c.path] : [c.path] });
          await app.refreshStatus();
        },
      },
    });
  };

  const branch = status.checkout.branch;
  const position = aheadBehind(status.checkout);

  const items = (c: Change): MenuItem[] => [
    { label: c.conflict ? "Resolve conflict" : "Show diff", run: () => app.open({ kind: c.conflict ? "conflict" : "diff", path: c.path, checkout }) },
    { label: "Open file", run: () => app.open({ kind: "file", path: c.path, checkout }) },
    ...(canUnstage(c) ? [{ label: "Unstage", disabled: !!why, separated: true, run: () => void app.unstage(c) }] : []),
    { label: "Revert...", disabled: !!why, danger: true, separated: !canUnstage(c), run: () => revert(c) },
    { label: "Copy path", separated: true, run: () => void copyOrSay(c.path, (t) => app.say(t)) },
  ];

  return (
    <>
      {header}
      <div class="tool-body changes-list">
        {menu.node}
        <StatusError />
        {shared(sessions.filter((s) => s.projectId === base.projectId && s.checkout === status.checkout.path)).map((s) => (
          <Card key={s.checkout}>
            <b class="is-waiting">Overlap: {s.files.map(baseOf).join(", ")}</b>
            <span>
              {s.sessions.length === 2 ? "Two" : s.sessions.length} sessions edited {s.files.length === 1 ? "it" : "them"} in {checkoutName(s)}.
            </span>
          </Card>
        ))}
        {pushRejected && (
          <Card tone="error">
            <b role="alert">Push rejected</b>
            {/fetch first|non-fast-forward/.test(pushRejected) && <span>The remote has commits you do not have.</span>}
            <pre class="output">{pushRejected.replace(/^git push failed\n/, "")}</pre>
            <Button
              small
              disabledReason={why}
              busyLabel={busy === "pull" || busy === "push" ? "Working..." : undefined}
              onClick={() =>
                void app.pullThenPush()
              }
            >
              Pull, then push
            </Button>
          </Card>
        )}
        {status.merging && (
          <Card tone="waiting">
            <b>Merge in progress</b>
            <span>Resolve any conflicts and commit, or abort to put {branch} back as it was.</span>
            <Button
              small
              disabledReason={why}
              onClick={() =>
                app.store.set({
                  dialog: {
                    kind: "confirm",
                    title: "Abort the merge?",
                    text: `Puts ${branch} back as it was. Resolutions made so far are lost.`,
                    action: "Abort merge",
                    busy: "Aborting...",
                    danger: true,
                    run: async () => {
                      await app.transport.call("vcs.mergeAbort", base);
                      await app.refreshStatus();
                    },
                  },
                })
              }
            >
              Abort merge
            </Button>
          </Card>
        )}
        {changes.length === 0 && <Placeholder>No changes in {branch}</Placeholder>}
        {changes.map((c) => (
          <div class="change" key={c.path} onContextMenu={(e) => menu.open(e, items(c))}>
            <Checkbox
              label={c.path}
              hideLabel
              checked={!off.has(c.path)}
              disabled={app.readOnly}
              onChange={(on) => {
                const next = new Set(off);
                if (on) next.delete(c.path);
                else next.add(c.path);
                setOff(next);
              }}
            />
            <div class="grow change-names">
              <button
                type="button"
                class="change-path"
                title={c.path}
                aria-label={`Show diff of ${c.path}`}
                onClick={() => app.open({ kind: c.conflict ? "conflict" : "diff", path: c.path, checkout })}
              >
                {baseOf(c.path)}
              </button>
              <span class={c.conflict ? "list-line is-bad" : "list-line"}>
                {c.conflict
                  ? "conflict"
                  : sessions
                      .filter((s) => s.projectId === base.projectId && s.checkout === status.checkout.path && s.filesTouched?.includes(c.path)).map((s) => s.name).join(", ") ||
                    "no session recorded"}
              </span>
            </div>
            {canUnstage(c) && (
              <Button small variant="link" disabledReason={why} onClick={() => void app.unstage(c)}>
                Unstage
              </Button>
            )}
            <Button small variant="link" disabledReason={why} onClick={() => revert(c)}>
              Revert
            </Button>
          </div>
        ))}
      </div>
      <div class="tool-foot commit">
        <textarea
          class="input"
          rows={1}
          aria-label="Commit message"
          placeholder="Commit message"
          value={message}
          disabled={app.readOnly}
          onInput={(e) => setMessage(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void commit();
            }
          }}
        />
        {unsaved.length > 0 && <span class="muted">{plural(unsaved.length, "checked file has", "checked files have")} unsaved edits that will not be committed.</span>}
        {error && (
          <pre class="output is-bad" role="alert">
            {error}
          </pre>
        )}
        <div class="actions">
          <Button
            variant="primary"
            busyLabel={busy === "commit" ? "Committing..." : undefined}
            disabledReason={why ?? (checked.length === 0 && !(status.merging && changes.length === 0) ? "No file is checked" : !message.trim() ? "Write a commit message" : undefined)}
            onClick={() => void commit()}
          >
            {`Commit ${checked.length}`}
          </Button>
          <Button onClick={() => app.showReview(checkout)}>Review</Button>
        </div>
      </div>
      <div class="tool-foot changes-git">
        <span>
          <b>{branch}</b> <b class="muted">{position}</b>
        </span>
        <div class="actions">
          <Button disabledReason={why} busyLabel={busy === "fetch" ? "Fetching..." : undefined} onClick={() => void app.git("fetch")}>
            Fetch
          </Button>
          <Button disabledReason={why} busyLabel={busy === "pull" ? "Pulling..." : undefined} onClick={() => void app.git("pull")}>
            Pull
          </Button>
          <Button disabledReason={why} busyLabel={busy === "push" ? "Pushing..." : undefined} onClick={() => void app.git("push")}>
            Push
          </Button>
        </div>
      </div>
    </>
  );
}

/** A cell's line as a comment names it. An unchanged line is named once, on the right. */
const cellAt = (path: string, cell: Cell | undefined, sign: "-" | "+"): DiffLineAt | undefined =>
  cell && (sign === "+" || cell.changed) ? { path, side: sign === "+" ? "new" : "old", line: cell.line, text: cell.text } : undefined;

const rowLines = (path: string, rows: Row[]) => rows.flatMap((r) => [cellAt(path, r.left, "-"), cellAt(path, r.right, "+")].filter((x) => x !== undefined));

function Half({ cell, sign, at }: { cell: Cell | undefined; sign: "-" | "+"; at?: DiffLineAt }) {
  const kind = !cell ? " is-none" : !cell.changed ? "" : sign === "+" ? " is-added" : " is-removed";
  return (
    <>
      {at ? <LineNumber at={at} class={"diff-num" + kind} /> : <span class={"diff-num" + kind}>{cell?.line}</span>}
      <span class={"diff-sign" + kind}>{cell?.changed ? (sign === "+" ? "+" : "−") : ""}</span>
      <span class={"diff-text" + kind}>{cell?.text}</span>
    </>
  );
}

export function DiffTab({ tab }: { tab: Extract<Tab, { kind: "diff" }> }) {
  const app = useApp();
  const { status, projectId, conn } = useAppState();
  const [diff, setDiff] = useState<DiffResult | { error: string }>();
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    app.transport.call("vcs.diff", { projectId: projectId!, checkout: tab.checkout, path: tab.path, staged: false }).then(
      (r) => current && setDiff(r),
      (e: Error) => current && setDiff({ error: e.message }),
    );
    return () => {
      current = false;
    };
  }, [tab.path, tab.checkout, status, conn.status]);
  const text = diff && "diff" in diff && !diff.binary ? diff.diff : "";
  const rows = useMemo(() => sideBySide(text), [text]);
  const lines = useMemo(() => rowLines(tab.path, rows), [rows]);
  const commenting = useCommenting(tab.checkout, lines);

  if (!diff) return <Loading text="Opening..." />;
  if ("error" in diff) return <Banner tone="error" title="Cannot show the diff">{diff.error}</Banner>;
  if (diff.binary) return <div class="centre">This file is not text</div>;
  return (
    <CommentsProvider value={commenting}>
      <div class="diff">
        <div class="crumbs">
          <span title={tab.path}>Uncommitted change. Left: HEAD. Right: on disk.</span>
          <span class="grow" />
          <Button small variant="link" onClick={() => app.open({ kind: "file", path: tab.path, checkout: tab.checkout })}>
            Open file
          </Button>
        </div>
        <CommentsBar />
        {rows.length === 0 && <Placeholder>No differences to show.</Placeholder>}
        <div class="diff-rows">
          {rows.map((r, i) => {
            if (r.hunk !== undefined) {
              return (
                <div class="diff-hunk" key={i}>
                  {r.hunk}
                </div>
              );
            }
            const left = cellAt(tab.path, r.left, "-");
            const right = cellAt(tab.path, r.right, "+");
            return (
              <Fragment key={i}>
                <div class="diff-row">
                  <Half cell={r.left} sign="-" at={left} />
                  <Half cell={r.right} sign="+" at={right} />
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
