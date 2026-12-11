// The changed files, commit, push, pull and fetch. A file's diff opens in a
// tab of its own (DiffTab.tsx), as review does.
import { useEffect } from "preact/hooks";
import { useAction } from "../app/action.ts";
import type { Change } from "../../../proto/ts/proto.ts";
import { Button, Card, Checkbox, Placeholder } from "../controls/index.ts";
import { Loading, StatusError, ToolHeader, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import { refocus } from "../app/dockfocus.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { canUnstage, revertText } from "./diff.ts";

import { shared } from "../trees/model.ts";
import { checkoutName } from "../sessions/model.ts";
import { aheadBehind, plural } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";
import { gitLogItem } from "../gitlog/model.ts";
import { operate, operationText, underWay } from "../gitlog/ops.ts";
import { committedWhole } from "./git.ts";
import type { Operation } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";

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
  const op = underWay(status);
  const position = aheadBehind(status.checkout);

  const items = (c: Change): MenuItem[] => [
    { label: c.conflict ? "Resolve conflict" : "Show diff", run: () => app.open({ kind: c.conflict ? "conflict" : "diff", path: c.path, checkout }) },
    { label: "Open file", run: () => app.open({ kind: "file", path: c.path, checkout }) },
    ...(c.index === "?" ? [] : [gitLogItem((t) => app.open(t), checkout, c.path)]),
    ...(canUnstage(c) ? [{ label: "Unstage", disabled: !!why, separated: true, run: () => void app.unstage(c) }] : []),
    { label: "Revert...", disabled: !!why, danger: true, separated: !canUnstage(c), run: () => revert(c) },
    copyItem("Copy path", c.path, (t) => app.say(t)),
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
        {op && <OperationCard op={op} branch={branch} base={base} />}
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
            disabledReason={
              why ??
              (op === "rebase"
                ? "Continue the rebase instead"
                : checked.length === 0 && !(committedWhole(status) && changes.length === 0)
                  ? "No file is checked"
                  : !message.trim()
                    ? "Write a commit message"
                    : undefined)
            }
            onClick={() => void commit()}
          >
            {`Commit ${checked.length}`}
          </Button>
          <Button onClick={() => app.showReview(checkout)}>Review</Button>
          <Button onClick={() => app.open({ kind: "gitLog", checkout })}>Git log</Button>
        </div>
      </div>
      <div class="tool-foot changes-git">
        <span>
          {app.readOnly ? (
            <b>{branch}</b>
          ) : (
            <Button small variant="link" label={`Branches, on ${branch || "a detached HEAD"}`} onClick={() => app.store.set({ dialog: { kind: "branches" } })}>
              <b>{branch || "Detached HEAD"}</b>
            </Button>
          )}{" "}
          <b class="muted">{position}</b>
        </span>
        <div class="actions">
          {!app.readOnly && (
            <>
              <Button disabledReason={why ?? (op ? "Finish what is under way first" : changes.length === 0 ? "No changes to stash" : undefined)} onClick={() => stash(app, base)}>
                Stash...
              </Button>
              <Button onClick={() => app.open({ kind: "stashes", checkout })}>Stashes</Button>
            </>
          )}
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

type Base = { projectId: string; checkout: string };

/** Asks for a message and puts the checkout's tracked changes aside. */
function stash(app: Controller, base: Base): void {
  app.store.set({
    dialog: {
      kind: "rename",
      title: "Stash the changes",
      value: "",
      label: "Message",
      action: "Stash",
      run: async (message) => {
        await app.transport.call("vcs.stash", { ...base, message });
        app.say("Stashed the changes.");
        await app.refreshStatus();
      },
    },
  });
}

/** The merge, cherry-pick or rebase under way, with its way out and, for a rebase, its way on. */
function OperationCard({ op, branch, base }: { op: Operation; branch: string; base: Base }) {
  const app = useApp();
  const why = app.whyReadOnly;
  const { title, text } = operationText(op, branch);
  const what = title.split(" ")[0]!.toLowerCase();
  const abort = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Abort the ${what}?`,
        text: `Puts ${branch || "the checkout"} back as it was. Resolutions made so far are lost.`,
        action: `Abort ${what}`,
        busy: "Aborting...",
        danger: true,
        run: async () => {
          await app.transport.call("vcs.abort", base);
          await app.refreshStatus();
        },
      },
    });
  const action = useAction();
  return (
    <Card tone="waiting">
      <b>{title}</b>
      <span>{text}</span>
      {op === "rebase" && (
        <Button small disabledReason={why} busyLabel={action.busy ? "Continuing..." : undefined} onClick={() => void action.run(() => operate(app, base.checkout, () => app.transport.call("vcs.continue", base), "The rebase is done."))}>
          Continue rebase
        </Button>
      )}
      <Button small disabledReason={why} onClick={abort}>
        Abort {what}
      </Button>
      {action.error && <pre class="output is-bad" role="alert">{action.error}</pre>}
    </Card>
  );
}

/** A cell's line as a comment names it. An unchanged line is named once, on the right. */
