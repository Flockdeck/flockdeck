// The changed files, commit, push, pull and fetch. A file's diff opens in a
// tab of its own (DiffTab.tsx), as review does.
import { Writers } from "./Writers.tsx";
import { SubjectHint } from "./SubjectHint.tsx";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Change, LastCommit, Session } from "../../../proto/ts/proto.ts";
import { Announce, Button, Card, Checkbox, Empty, Placeholder } from "../controls/index.ts";
import { Loading, StatusError, useMenu, type MenuItem } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { Windowed, type WindowControl } from "../app/windowed.tsx";
import { TypeAhead, type AllRows } from "../app/roving.ts";
import { refocus } from "../controls/opener.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { canUnstage, revertManyText } from "./diff.ts";
import { recentByFirstLine, recentMessages } from "./messages.ts";
import { shared } from "../trees/model.ts";
import { checkoutName } from "../sessions/model.ts";
import { aheadBehind, plural, visible } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";
import { fileItems } from "../files/fileMenu.ts";
import { underWay } from "../gitlog/ops.ts";
import { OperationCard } from "./OperationCard.tsx";
import { commitBlocked, commitLabel, commitWay, noChangesText } from "./git.ts";
import { PullModeNote } from "./PullModeNote.tsx";
import { undoLastCommit } from "../gitlog/branchops.ts";
import { ignore } from "../files/ignore.ts";
import { BisectCard } from "../gitlog/Bisect.tsx";
import { applyClipboardPatch, copyPatch } from "./patch.ts";
import type { Controller } from "../app/controller.ts";
import { OwnerButton } from "../app/owner.tsx";
import { RepoPicker } from "../repos/RepoPicker.tsx";
import { AllChanges } from "../repos/AllChanges.tsx";
import { severalRepos } from "../repos/repos.ts";
import { ShelfList, shelve } from "./Shelf.tsx";
import { remoteFailure } from "./remotefail.ts";
import { errorText } from "../app/errors.ts";

/** What an amend replaces, and what pushing it then meets. */
const amendText = (last: LastCommit) =>
  last.pushed.length > 0
    ? `Replaces "${visible(last.subject)}", which is already on ${last.pushed.map(visible).join(", ")}. A plain push is then refused there; Push... offers to replace it with force with lease.`
    : `Replaces "${visible(last.subject)}".`;

/**
 * Whether two session lists say the same about who edited what, which is all
 * the list shows of them: most session events change only a state.
 */
function sameEdits(a: readonly Session[], b: readonly Session[]): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  return a.every((x, i) => {
    const y = b[i]!;
    const files = x.filesTouched ?? [];
    const others = y.filesTouched ?? [];
    return (
      x.id === y.id && x.name === y.name && x.projectId === y.projectId && x.checkout === y.checkout && (x.state === "exited") === (y.state === "exited") &&
      files.length === others.length && files.every((f, j) => f === others[j])
    );
  });
}

export function ChangesTool() {
  const app = useApp();
  const { status, statusError, projectId, repos, pushRejected, unchecked: off, commitMessage: message, amending, gitBusy: busy, gitError: error } = useAppPick(
    "status", "statusError", "projectId", "checkout", "repos", "repo", "changesRepo", "pushRejected", "unchecked", "commitMessage", "amending", "gitBusy", "gitError", "conn", "projects",
  );
  // In a project folder that holds repositories, the one picked.
  const checkout = app.gitCheckout();
  const sessions = useSelect(app.store, (s) => s.sessions ?? [], sameEdits);
  const setMessage = (commitMessage: string) => app.store.set({ commitMessage });
  const setOff = (unchecked: ReadonlySet<string>) => app.store.set({ unchecked });
  // The command box offers the menu of the changed file in hand, once the status is read.
  const menu = useMenu();
  // The rows' handlers, one object across redraws, so that typing a commit
  // message or a status read that leaves a row as it was does not draw it again.
  const on = useRef(noHandlers);
  const list = useRef<HTMLDivElement>(null);
  const messageBox = useRef<HTMLTextAreaElement>(null);
  const rowWindow = useRef<WindowControl>(undefined);
  // Typing a name moves to the file, drawn or not.
  const [typing] = useState(() => new TypeAhead());
  useEffect(() => () => typing.stop(), []);

  useEffect(() => {
    void app.refreshStatus();
  }, [projectId, checkout]);

  const header = (
    <ToolHeader title="Changes">
      <RepoPicker />
    </ToolHeader>
  );
  if (!app.project) return header;
  // Every repository of the folder, each in its own group.
  if (app.grouped()) return <AllChanges header={header} />;
  // A folder of repositories is not one itself; which it holds is read first.
  if (status === "nogit" && repos !== undefined && !severalRepos(repos)) {
    return (
      <>
        {header}
        <Empty title="This folder is not a git repository">Changes, worktrees and review need git. Files, the editor and Claude still work.</Empty>
      </>
    );
  }
  if (!status || status === "nogit") {
    return (
      <>
        {header}
        {statusError ? <StatusError /> : <Loading text="Loading changes..." />}
      </>
    );
  }

  const base = { projectId: app.project.id, checkout };
  const recent = recentMessages(app.storage, base.projectId);
  const changes = status.changes;
  const checked = changes.filter((c) => !off.has(c.path));
  const why = app.whyReadOnly;

  const unsaved = checked.filter((c) => {
    const b = app.buffers.get(fileKey({ projectId: base.projectId, ...app.projectFile(checkout, c.path) }));
    return b && isDirty(b);
  });

  const way = commitWay(checked, app);
  const commit = async (whole = false) => {
    if (why) return;
    await app.commit(checked, whole);
    // The button is disabled once the message is cleared.
    refocus(".commit textarea");
  };

  const revert = (cs: Change[]) => {
    app.store.set({
      dialog: {
        kind: "confirm",
        ...revertManyText(cs),
        run: async () => {
          // A rename is reverted with both of its paths.
          await app.transport.call("vcs.revert", { ...base, paths: cs.flatMap((c) => (c.from ? [c.from, c.path] : [c.path])) });
          await app.refreshStatus();
        },
      },
    });
  };

  const branch = visible(status.checkout.branch);
  const op = underWay(status);
  const position = aheadBehind(status.checkout);

  // The files c's menu acts on: the checked ones, when c is one.
  const chosen = (c: Change) => (checked.length > 1 && !off.has(c.path) ? checked : [c]).filter((x) => !x.conflict).map((x) => x.path);
  // The tracked files a stash from c's menu takes.
  const toStash = (c: Change) => (checked.length > 1 && !off.has(c.path) ? checked : [c]).filter((x) => x.index !== "?").map((x) => x.path);
  menu.offer(() => {
    const c = changes.find((x) => x.path === menu.inHand());
    return c && { what: visible(c.path), items: items(c) };
  });
  const items = (c: Change): MenuItem[] => [
    { label: c.conflict ? "Resolve conflict" : "Show diff", run: () => app.open({ kind: c.conflict ? "conflict" : "diff", path: c.path, checkout }) },
    { label: "Open file", run: () => app.open({ kind: "file", path: c.path, checkout }) },
    ...fileItems(app, checkout, c.path, { untracked: c.index === "?" }),
    ...(canUnstage(c) ? [{ label: "Unstage", owner: true, disabled: !!why, separated: true, run: () => void app.unstage(c) }] : []),
    { label: "Revert...", owner: true, disabled: !!why, danger: true, separated: !canUnstage(c), run: () => revert([c]) },
    // The checked files, when this is one of several.
    ...(checked.length > 1 && !off.has(c.path) ? [{ label: `Revert ${checked.length} checked files...`, owner: true, disabled: !!why, danger: true, run: () => revert(checked) }] : []),
    // Only tracked changes are stashed, so an untracked file is not offered.
    ...(c.index !== "?"
      ? [
          {
            label: toStash(c).length > 1 ? `Stash ${toStash(c).length} checked files...` : "Stash this file...",
            owner: true, disabled: !!why || !!op,
            run: () => stash(app, base, toStash(c)),
          },
        ]
      : []),
    ...(c.conflict
      ? []
      : [
          {
            label: chosen(c).length > 1 ? `Shelve ${chosen(c).length} checked files...` : "Shelve this file...",
            owner: true, disabled: !!why || !!op,
            run: () => shelve(app, base, { paths: chosen(c) }),
          },
        ]),
    ...(c.index === "?"
      ? [{ label: "Add to .gitignore", owner: true, disabled: !!why, run: () => void app.attempt(() => ignore(app, { projectId: projectId!, checkout }, c.path, c.path.endsWith("/"))) }]
      : []),
    ...(c.index !== "?" ? [{ label: toStash(c).length > 1 ? `Copy ${toStash(c).length} checked files as a patch` : "Copy as patch", run: () => void app.attempt(() => copyPatch(app, base, toStash(c))) }] : []),
  ];

  // Who edited each file, worked out once rather than for each row.
  const touchedBy = new Map<string, string[]>();
  for (const s of sessions) {
    if (s.projectId !== base.projectId || s.checkout !== status.checkout.path) continue;
    for (const f of s.filesTouched ?? []) touchedBy.set(f, [...(touchedBy.get(f) ?? []), s.name]);
  }
  on.current = {
    menu: (e, c) => menu.open(e, items(c)),
    check: (path, on) => {
      const next = new Set(off);
      if (on) next.delete(path);
      else next.add(path);
      setOff(next);
    },
    open: (path, conflict) => app.open({ kind: conflict ? "conflict" : "diff", path, checkout }),
    unstage: (c) => void app.unstage(c),
    revert: (c) => revert([c]),
  };
  const everyChange: AllRows = {
    count: changes.length,
    name: (i) => visible(baseOf(changes[i]!.path)),
    indexOf: (el) => Number(el.closest<HTMLElement>("[data-row]")?.dataset.row ?? -1),
    go: (i) => rowWindow.current?.reveal(i, (row) => row.querySelector<HTMLElement>(".change-path")?.focus()),
  };

  return (
    <>
      {header}
      {/* From the files, the key that commits goes to the message first: each row has several Tab stops. */}
      <div
        class="tool-body changes-list"
        ref={list}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || !(e.ctrlKey || e.metaKey) || !messageBox.current || messageBox.current.disabled) return;
          e.preventDefault();
          messageBox.current.focus();
        }}
      >
        {menu.node}
        <StatusError />
        {shared(sessions.filter((s) => s.projectId === base.projectId && s.checkout === status.checkout.path)).map((s) => (
          <Card key={s.checkout}>
            <b class="is-waiting">Overlap: {s.files.map((f) => visible(baseOf(f))).join(", ")}</b>
            <span>
              {s.sessions.length === 2 ? "Two" : s.sessions.length} sessions edited {s.files.length === 1 ? "it" : "them"} in {checkoutName(s)}.
            </span>
          </Card>
        ))}
        {pushRejected && (
          <Card tone="error">
            <b role="alert">Push rejected</b>
            <span>{remoteFailure(pushRejected)}</span>
            <pre class="output">{pushRejected.replace(/^git push failed\n/, "")}</pre>
            <OwnerButton
              small
              busyLabel={busy === "pull" || busy === "push" ? "Working..." : undefined}
              onClick={() =>
                void app.pullThenPush()
              }
            >
              Pull, then push
            </OwnerButton>
            <OwnerButton small onClick={() => app.store.set({ dialog: { kind: "push" } })}>
              Push...
            </OwnerButton>
          </Card>
        )}
        {op === "bisect" ? <BisectCard base={base} revision={status} /> : op && <OperationCard op={op} branch={branch} base={base} progress={status?.progress} conflicts={changes.filter((c) => c.conflict).map((c) => c.path)} />}
        {changes.length === 0 && <Placeholder>{noChangesText(branch)}</Placeholder>}
        {changes.length > 0 && (
          <div role="list" aria-label="Changed files" onFocusIn={menu.hold} onKeyDown={(e) => typing.key(e, e.currentTarget, ".change", everyChange)}>
            <Windowed
              count={changes.length}
              scroller={list}
              control={rowWindow}
              keyOf={(i) => changes[i]!.path}
              row={(i) => {
                const c = changes[i]!;
                return (
                  <ChangeRow
                    key={c.path}
                    path={c.path}
                    from={c.from}
                    index={c.index}
                    worktree={c.worktree}
                    conflict={c.conflict}
                    checked={!off.has(c.path)}
                    by={c.conflict ? "" : touchedBy.get(c.path)?.join(", ") ?? ""}
                    why={why}
                    place={i + 1}
                    of={changes.length}
                    on={on}
                  />
                );
              }}
            />
          </div>
        )}
        <ShelfList base={base} />
      </div>
      <div class="tool-foot commit">
        <textarea
          ref={messageBox}
          class="input"
          rows={1}
          aria-label="Commit message"
          // The key that commits is said where the message is typed.
          placeholder={`Commit message (${isMac() ? "Cmd" : "Ctrl"}+Enter commits)`}
          aria-keyshortcuts={isMac() ? "Meta+Enter" : "Control+Enter"}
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
        <SubjectHint message={message} />
        {way.note && <span class="muted">{way.note}</span>}
        <Writers folder={checkout} checked={checked.map((c) => c.path)} />
        <div class="commit-options">
          <Checkbox
            label="Amend last commit"
            checked={!!amending}
            disabledReason={app.whyReadOnly ?? (op ? "Finish or abort the operation in progress first" : !status.head ? "Nothing is committed yet" : undefined)}
            onChange={(on) => void app.amend(on)}
          />
          <button
            type="button"
            class="btn btn-link btn-small"
            aria-haspopup="menu" aria-expanded={menu.isOpen}
            disabled={app.readOnly || recent.length === 0}
            title={recent.length === 0 ? "No message has been committed here yet" : undefined}
            onClick={(e) =>
              menu.open(
                e,
                recentByFirstLine(recent).map(([label, m]) => ({
                  label,
                  run: () => {
                    setMessage(m);
                    // The box, not the button, is where the next key goes.
                    document.querySelector<HTMLTextAreaElement>(".commit textarea")?.focus();
                  },
                })),
                undefined,
                "Filter recent messages",
              )
            }
          >
            Recent messages
          </button>
          <OwnerButton
            small
            variant="link"
            disabledReason={op ? "Finish or abort the operation in progress first" : !status.head ? "Nothing is committed yet" : undefined}
            onClick={() => void undoLastCommit(app, { projectId: projectId!, checkout }, setMessage).catch((e) => app.store.set({ gitError: errorText(e, app.machine) }))}
          >
            Undo last commit...
          </OwnerButton>
          <Button small variant="link" disabledReason={!status.head ? "Nothing is committed yet" : undefined} onClick={() => void app.open({ kind: "compareTree", checkout })}>
            Compare with branch...
          </Button>
          <Button small variant="link" disabledReason={!status.head ? "Nothing is committed yet" : undefined} onClick={() => void app.open({ kind: "compareBranches", checkout, ...(status.checkout.branch && { a: status.checkout.branch }) })}>
            Compare branches...
          </Button>
          <OwnerButton small variant="link" disabledReason={op ? "Finish or abort the operation in progress first" : undefined} onClick={() => void app.attempt(() => applyClipboardPatch(app, base))}>
            Apply patch from clipboard...
          </OwnerButton>
        </div>
        {amending && <span class={amending.pushed.length > 0 ? "is-waiting" : "muted"}>{amendText(amending)}</span>}
        <Announce text={amending ? amendText(amending) : ""} />
        {unsaved.length > 0 && <span class="muted">{plural(unsaved.length, "checked file has", "checked files have")} unsaved edits that will not be committed.</span>}
        {error && (
          <div role="alert">
            {remoteFailure(error) && <p class="is-bad">{remoteFailure(error)}</p>}
            <pre class="output is-bad">{error}</pre>
          </div>
        )}
        <div class="actions">
          <OwnerButton
            variant="primary"
            busyLabel={busy === "commit" ? (amending ? "Amending..." : "Committing...") : undefined}
            disabledReason={commitBlocked(status, { checked: checked.length, amending: !!amending, message })}
            onClick={() => void commit()}
          >
            {commitLabel(checked.length, !!amending, way.stagedParts)}
          </OwnerButton>
          {/* A partly staged file goes as staged; the whole of it is a choice. */}
          {way.stagedParts && (
            <OwnerButton variant="link" disabledReason={commitBlocked(status, { checked: checked.length, amending: !!amending, message })} onClick={() => void commit(true)}>
              {amending ? "Amend with whole files" : "Commit whole files"}
            </OwnerButton>
          )}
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
              <OwnerButton disabledReason={op ? "Finish or abort the operation in progress first" : changes.length === 0 ? "No changes to stash" : undefined} onClick={() => stash(app, base)}>
                Stash...
              </OwnerButton>
              <Button onClick={() => app.open({ kind: "stashes", checkout })}>Stashes</Button>
              <OwnerButton
                disabledReason={op ? "Finish or abort the operation in progress first" : checked.filter((x) => !x.conflict).length === 0 ? "Check the files to shelve" : undefined}
                onClick={() => shelve(app, base, { paths: checked.filter((x) => !x.conflict).map((x) => x.path) })}
              >
                Shelve...
              </OwnerButton>
            </>
          )}
          <OwnerButton busyLabel={busy === "fetch" ? "Fetching..." : undefined} onClick={() => void app.git("fetch")}>
            Fetch
          </OwnerButton>
          <OwnerButton busyLabel={busy === "pull" ? "Pulling..." : undefined} onClick={() => void app.git("pull")}>
            Pull
          </OwnerButton>
          <PullModeNote />
          <OwnerButton busyLabel={busy === "push" ? "Pushing..." : undefined} onClick={() => app.store.set({ dialog: { kind: "push" } })}>
            Push...
          </OwnerButton>
        </div>
      </div>
    </>
  );
}

type Base = { projectId: string; checkout: string };

/** Asks for a message and puts the checkout's tracked changes aside: all of them, or only those of paths. */
const noHandlers: RowHandlers = { menu() {}, check() {}, open() {}, unstage() {}, revert() {} };

export interface RowHandlers {
  menu(e: MouseEvent, c: Change): void;
  check(path: string, on: boolean): void;
  open(path: string, conflict: boolean): void;
  unstage(c: Change): void;
  revert(c: Change): void;
}

/** A changed file's row. Drawn again only when its own props change. */
export const ChangeRow = memo(function ChangeRow(
  p: Change & { checked: boolean; by: string; why: string | undefined; place: number; of: number; on: { current: RowHandlers } },
) {
  const c: Change = { path: p.path, from: p.from, index: p.index, worktree: p.worktree, conflict: p.conflict };
  // Its place in the list is said, since a long list draws only the rows in sight.
  return (
    <div class="change" role="listitem" data-menu-key={c.path} aria-setsize={p.of} aria-posinset={p.place} onContextMenu={(e) => p.on.current.menu(e, c)}>
      <Checkbox label={visible(p.path)} hideLabel checked={p.checked} disabledReason={p.why} onChange={(on) => p.on.current.check(p.path, on)} />
      <div class="grow change-names">
        <button
          type="button"
          class="change-path"
          title={visible(p.path)}
          aria-label={`Show diff of ${visible(p.path)}`}
          onClick={() => p.on.current.open(p.path, p.conflict)}
        >
          {visible(baseOf(p.path))}
        </button>
        <span class={p.conflict ? "list-line is-bad" : "list-line"}>{p.conflict ? "conflict" : p.by || "no session recorded"}</span>
      </div>
      {canUnstage(c) && (
        <OwnerButton small variant="link" onClick={() => p.on.current.unstage(c)}>
          Unstage
        </OwnerButton>
      )}
      <OwnerButton small variant="link" onClick={() => p.on.current.revert(c)}>
        Revert
      </OwnerButton>
    </div>
  );
});

export function stash(app: Controller, base: Base, paths?: string[]): void {
  // One file is named: it may be the row the menu was opened on, not a checked one.
  const some = !paths ? "" : paths.length === 1 ? visible(paths[0]!) : `${paths.length} checked files`;
  app.store.set({
    dialog: {
      kind: "rename",
      title: paths ? `Stash the changes to ${some}` : "Stash the changes",
      value: "",
      label: "Message",
      action: "Stash",
      run: async (message) => {
        await app.transport.call("vcs.stash", { ...base, message, ...(paths ? { paths } : {}) });
        app.say(paths ? `Stashed the changes to ${some}.` : "Stashed the changes.");
        await app.refreshStatus();
      },
    },
  });
}


/** A cell's line as a comment names it. An unchanged line is named once, on the right. */
