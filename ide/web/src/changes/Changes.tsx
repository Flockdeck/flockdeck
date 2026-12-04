// d-changes: the changed files, commit, push, pull and fetch, and the side by
// side diff. Review and overlap warnings are milestone 4 and are not shown.
import { useEffect, useState } from "preact/hooks";
import type { Change, DiffResult } from "../../../proto/ts/proto.ts";
import { Banner, Button, Card, Checkbox, Placeholder } from "../controls/index.ts";
import { Loading, ToolHeader } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { HostError } from "../net/transport.ts";
import { sideBySide, untracked, type Cell } from "./diff.ts";

export function ChangesTool() {
  const app = useApp();
  const { status, projectId, checkout, sessions = [], pushRejected } = useAppState();
  const [off, setOff] = useState<Set<string>>(new Set());
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState<"commit" | "fetch" | "pull" | "push">();
  const [error, setError] = useState<string>();

  useEffect(() => {
    void app.refreshStatus();
  }, [projectId, checkout]);

  const header = <ToolHeader title="Changes" />;
  if (!app.project) return header;
  if (status === "nogitbinary") {
    return (
      <>
        {header}
        <Placeholder>git was not found on {app.machine}</Placeholder>
      </>
    );
  }
  if (status === "nogit") {
    return (
      <>
        {header}
        <div class="empty">
          <b>This folder is not a git repository</b>
          <p class="muted">Changes, worktrees and review need git. Files, editor and Claude work.</p>
        </div>
      </>
    );
  }
  if (!status) {
    return (
      <>
        {header}
        <Loading text="Loading changes..." />
      </>
    );
  }

  const base = { projectId: app.project.id, checkout };
  const changes = status.changes;
  const checked = changes.filter((c) => !off.has(c.path));
  const why = app.readOnly ? "Not available while read only" : undefined;

  const run = async (what: "commit" | "fetch" | "pull" | "push", action: () => Promise<unknown>) => {
    setBusy(what);
    setError(undefined);
    try {
      await action();
      if (what === "push" || what === "pull") app.store.set({ pushRejected: undefined });
    } catch (e) {
      const err = e as HostError;
      const text = err.detail ? `${err.message}\n${err.detail}` : err.message;
      if (what === "push" && err.code === "git") app.store.set({ pushRejected: text });
      else if (err.code === "conflict") setError("The branch moved since it was shown. Check the changes and commit again.");
      else setError(text);
    }
    await app.refreshStatus();
    setBusy(undefined);
  };

  const unsaved = checked.filter((c) => {
    const b = app.buffers.get(fileKey({ ...base, path: c.path }));
    return b && isDirty(b);
  });

  const commit = () => {
    if (why || busy || !message.trim() || checked.length === 0) return;
    void run("commit", async () => {
      await app.transport.call("vcs.commit", {
        ...base,
        // A rename is committed with both of its paths.
        paths: checked.flatMap((c) => (c.from ? [c.from, c.path] : [c.path])),
        message,
        expectedHead: status.head || undefined,
      });
      setMessage("");
      setOff(new Set());
    });
  };

  const pull = () => run("pull", () => app.transport.call("vcs.pull", base));

  const revert = (c: Change) => {
    const isNew = untracked(c);
    app.store.set({
      dialog: {
        kind: "confirm",
        title: isNew ? `Delete ${c.path}?` : `Revert ${c.path}?`,
        text: isNew ? "It is not in git and cannot be recovered." : "Uncommitted changes in this file are lost.",
        action: isNew ? "Delete" : "Revert",
        busy: isNew ? "Deleting..." : "Reverting...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.revert", { ...base, paths: c.from ? [c.from, c.path] : [c.path] });
          await app.refreshStatus();
        },
      },
    });
  };

  const branch = status.checkout.branch;
  const { ahead, behind } = status.checkout;
  const position = [ahead ? `${ahead} ahead` : "", behind ? `${behind} behind` : ""].filter(Boolean).join(", ") || "up to date";

  return (
    <>
      {header}
      <div class="tool-body">
        {pushRejected && (
          <Card tone="error">
            <b role="alert">Push rejected</b>
            <pre class="output">{pushRejected}</pre>
            <Button
              small
              disabledReason={why}
              busyLabel={busy === "pull" || busy === "push" ? "Working..." : undefined}
              onClick={() =>
                void pull().then(() => run("push", () => app.transport.call("vcs.push", base)))
              }
            >
              Pull, then push
            </Button>
          </Card>
        )}
        {changes.length === 0 && <Placeholder>No changes in {branch}</Placeholder>}
        {changes.map((c) => (
          <div class="change" key={c.path}>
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
                onClick={() => app.open({ kind: "diff", path: c.path, checkout })}
              >
                {c.path.split("/").pop()}
              </button>
              <span class={c.conflict ? "list-line is-bad" : "list-line"}>
                {c.conflict
                  ? "conflict"
                  : sessions
                      .filter((s) => s.projectId === base.projectId && s.checkout === status.checkout.path && s.filesTouched?.includes(c.path)).map((s) => s.name).join(", ") ||
                    "no session reported it"}
              </span>
            </div>
            <Button small variant="link" disabledReason={why} onClick={() => revert(c)}>
              Revert
            </Button>
          </div>
        ))}
      </div>
      <div class="tool-foot commit">
        <textarea
          class="input"
          rows={3}
          aria-label="Commit message"
          placeholder="Commit message"
          value={message}
          disabled={app.readOnly}
          onInput={(e) => setMessage(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              commit();
            }
          }}
        />
        {unsaved.length > 0 && <span class="muted">{unsaved.length} checked file(s) have unsaved edits that will not be committed.</span>}
        {error && (
          <pre class="output is-bad" role="alert">
            {error}
          </pre>
        )}
        <div class="actions">
          <Button
            variant="primary"
            busyLabel={busy === "commit" ? "Committing..." : undefined}
            disabledReason={why ?? (checked.length === 0 ? "No file is checked" : !message.trim() ? "Write a commit message" : undefined)}
            onClick={commit}
          >
            {`Commit ${checked.length}`}
          </Button>
        </div>
        <div class="actions">
          <span class="muted grow">
            {branch} {position}
          </span>
          <Button small disabledReason={why} busyLabel={busy === "fetch" ? "Fetching..." : undefined} onClick={() => void run("fetch", () => app.transport.call("vcs.fetch", base))}>
            Fetch
          </Button>
          <Button small disabledReason={why} busyLabel={busy === "pull" ? "Pulling..." : undefined} onClick={() => void pull()}>
            Pull
          </Button>
          <Button small disabledReason={why} busyLabel={busy === "push" ? "Pushing..." : undefined} onClick={() => void run("push", () => app.transport.call("vcs.push", base))}>
            Push
          </Button>
        </div>
      </div>
    </>
  );
}

function Half({ cell, sign }: { cell: Cell | undefined; sign: "-" | "+" }) {
  const kind = !cell ? " is-none" : !cell.changed ? "" : sign === "+" ? " is-added" : " is-removed";
  return (
    <>
      <span class={"diff-num" + kind}>{cell?.line}</span>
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

  if (!diff) return <Loading text="Opening..." />;
  if ("error" in diff) return <Banner tone="error" title="Cannot show the diff">{diff.error}</Banner>;
  if (diff.binary) return <div class="centre">This file is not text</div>;
  const rows = sideBySide(diff.diff);
  return (
    <div class="diff">
      <div class="crumbs">
        <span>{tab.path}: uncommitted change. Left: HEAD. Right: on disk.</span>
        <span class="grow" />
        <Button small variant="link" onClick={() => app.openFile(tab.path)}>
          Open file
        </Button>
      </div>
      {rows.length === 0 && <Placeholder>No differences to show.</Placeholder>}
      <div class="diff-rows">
        {rows.map((r, i) =>
          r.hunk !== undefined ? (
            <div class="diff-hunk" key={i}>
              {r.hunk}
            </div>
          ) : (
            <div class="diff-row" key={i}>
              <Half cell={r.left} sign="-" />
              <Half cell={r.right} sign="+" />
            </div>
          ),
        )}
      </div>
      {diff.truncated && <Placeholder>The diff is cut short.</Placeholder>}
    </div>
  );
}
