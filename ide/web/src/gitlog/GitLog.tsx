// The git log of a checkout, a branch or a file, and one commit's changed files.
import { useEffect, useRef, useState } from "preact/hooks";
import { useCurrent } from "../app/store.ts";
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import { Announce, Button, Input, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { hostHas } from "../app/hostcaps.ts";
import { copyItem, copyOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { plural, visible } from "../app/text.ts";
import { ChangedFiles } from "./ChangedFiles.tsx";
import { startBisect } from "./Bisect.tsx";
import { BranchPick } from "./BranchPick.tsx";
import { cherryPick, newBranch, resetTo, revertCommit, undoLastCommit } from "./branchops.ts";
import { rebaseRange } from "./rebaseplan.ts";
import { tagsByCommit } from "./tagops.ts";
import { errorText } from "../app/errors.ts";
import { byline, logHeading, mergeMark, shortId } from "./model.ts";
import { ReadFailed, Waiting } from "../app/ReadFailed.tsx";

type TabOf<K> = Extract<Tab, { kind: K }>;

/** What the selection is for, said above the log: what its menu offers for this many. */
export function pickedText(n: number, readOnly: boolean, compares: boolean): string {
  const what = [...(n === 2 && compares ? ["compare"] : []), ...(readOnly ? [] : ["cherry-pick", "revert"])];
  const does = what.length ? ` Open the menu of one of them to ${what.length === 1 ? what[0] : `${what.slice(0, -1).join(", ")} or ${what.at(-1)}`} them.` : n === 1 && compares ? " Add another to compare the two." : "";
  return `${plural(n, "commit")} selected.${does}`;
}

export function GitLogTab({ tab }: { tab: TabOf<"gitLog"> }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const more = useAction();
  // The command box offers the menu of the commit in hand, once the log is read.
  const menu = useMenu();
  const open = useOpen();
  const [said, setSaid] = useState("");
  const rows = useRef<HTMLDivElement>(null);
  // The first commit Load more read, until it is drawn. The last page takes
  // Load more away, and the focus, which would fall to the page, goes to it.
  const loaded = useRef<string>(undefined);
  useEffect(() => {
    const id = loaded.current;
    const first = id && rows.current?.querySelector<HTMLElement>(`[data-commit="${id}"]`);
    if (!first) return;
    loaded.current = undefined;
    const at = document.activeElement;
    if (!at || at === document.body || !at.isConnected) first.focus();
  });
  // The filters narrow the log; with any, its first commit need not be HEAD.
  const [filter, setFilter] = useState({ author: "", text: "", path: "" });
  const path = tab.path ?? (filter.path.trim() || undefined);
  const filtered = !!(filter.author || filter.text || (!tab.path && filter.path.trim()));
  const ask = (cursor?: string) =>
    app.transport.call("vcs.log", {
      projectId: projectId!,
      checkout: tab.checkout,
      ref: tab.ref,
      path,
      cursor,
      ...(filter.author && { author: filter.author }),
      ...(filter.text && { text: filter.text }),
    });
  const follow = (again: () => void) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && (e.checkout ?? "") === tab.checkout && again())];
  const log = useLoad(() => ask(), [tab.checkout, tab.ref, path, filter.author, filter.text], { follow });
  // Commits picked with Ctrl or Shift and a click, or Select in a row's menu,
  // to cherry-pick or revert together, in the order the log lists them.
  const [picked, setPicked] = useState<string[]>([]);
  const anchor = useRef<string>(undefined);
  useEffect(() => setPicked([]), [tab.checkout, tab.ref, path, filter.author, filter.text]);
  // The page shown now, which a later render may have replaced.
  const shownPage = useCurrent(log.value);
  // Tags label the commits they name. A Watch device is not sent the refs.
  const refs = useLoad(() => (app.readOnly ? Promise.resolve(undefined) : app.transport.call("vcs.refs", { projectId: projectId!, checkout: tab.checkout })), [tab.checkout], { follow });
  const tagged = tagsByCommit(refs.value?.tags ?? []);

  const filters = (
    <div class="log-filters">
      <Input label="Filter by author" query value={filter.author} onInput={(author) => setFilter({ ...filter, author })} />
      <Input label="Filter by message" query value={filter.text} onInput={(text) => setFilter({ ...filter, text })} />
      {!tab.path && <Input label="Filter by path" query value={filter.path} onInput={(p) => setFilter({ ...filter, path: p })} />}
    </div>
  );
  if (log.error)
    return (
      <div class="diff">
        {filters}
        <ReadFailed load={log} title="Cannot show the git log" />
      </div>
    );
  const page = log.value;
  if (!page) return <Waiting text="Loading the git log..." load={log} />;

  const loadMore = () =>
    more.attempt(async () => {
      const r = await ask(page.next);
      // A filter changed, or the log was read again after a git change, while
      // this page was on its way: it belongs to a list no longer shown.
      if (shownPage.current !== page) return;
      log.set({ ...r, commits: [...page.commits, ...r.commits] });
      setSaid(`${plural(r.commits.length, "more commit")} loaded.`);
      loaded.current = r.commits[0]?.id;
    });
  const show = (c: CommitInfo) => open({ kind: "commit", checkout: tab.checkout, commit: c.id });
  const base = { projectId: projectId!, checkout: tab.checkout };
  const listed = page.commits.map((c) => c.id);
  const inOrder = (ids: string[]) => listed.filter((id) => ids.includes(id));
  const toggle = (id: string) => {
    anchor.current = id;
    setPicked((now) => (now.includes(id) ? now.filter((x) => x !== id) : inOrder([...now, id])));
  };
  const pickTo = (id: string) => {
    const from = listed.indexOf(anchor.current ?? id);
    const to = listed.indexOf(id);
    if (from < 0) return toggle(id);
    setPicked((now) => inOrder([...now, ...listed.slice(Math.min(from, to), Math.max(from, to) + 1)]));
  };
  const choose = (e: MouseEvent, c: CommitInfo) => {
    if (!(e.ctrlKey || e.metaKey || e.shiftKey)) return show(c);
    e.preventDefault();
    if (e.shiftKey) pickTo(c.id);
    else toggle(c.id);
  };
  const failed = (e: unknown) => app.say(errorText(e as Error, app.machine));
  const several = (c: CommitInfo): MenuItem[] | undefined => {
    if (picked.length < 2 || !picked.includes(c.id)) return undefined;
    const merges = page.commits.some((x) => picked.includes(x.id) && x.parents.length > 1);
    // The log lists the newest first: the second picked is the older.
    const [newer, older] = picked;
    return [
      ...(picked.length === 2 && hostHas(app, "compareCommits") ? [{ label: "Compare these two", run: () => open({ kind: "compareCommits", checkout: tab.checkout, from: older!, ref: newer! }) }] : []),
      // A Watch device only compares.
      ...(app.readOnly
        ? []
        : [
            { label: `Cherry-pick ${picked.length} commits`, run: () => void cherryPick(app, base, picked).then(() => setPicked([]), failed) },
            ...(merges ? [] : [{ label: `Revert ${picked.length} commits`, run: () => void revertCommit(app, base, picked).then(() => setPicked([]), failed) }]),
          ]),
      { label: "Clear selection", separated: true, run: () => setPicked([]) },
    ];
  };
  menu.offer(() => {
    const c = page.commits.find((x) => x.id === menu.inHand());
    return c && { what: `${shortId(c.id)} ${visible(c.subject)}`, items: items(c) };
  });
  const items = (c: CommitInfo): MenuItem[] => several(c) ?? [
    { label: "Show commit", run: () => show(c) },
    ...(tab.path && !tab.folder
      ? [
          { label: "Show diff of this file", run: () => open({ kind: "diff", path: tab.path!, checkout: tab.checkout, commit: c.id }) },
          { label: "Show the file at this commit", run: () => open({ kind: "fileAt", path: tab.path!, checkout: tab.checkout, ref: c.id }) },
          { label: "Compare with the working copy", run: () => open({ kind: "compareRef", path: tab.path!, checkout: tab.checkout, ref: c.id }) },
        ]
      : []),
    ...(tab.path ? [] : [{ label: "Compare with the working tree", run: () => open({ kind: "compareTree", checkout: tab.checkout, ref: c.id }) }]),
    copyItem("Copy commit id", c.id, (t) => app.say(t), () => setSaid("Copied the commit id.")),
    // Two picked are compared; on the phone this is the way to pick, with no Ctrl.
    { label: picked.includes(c.id) ? "Remove from selection" : "Add to selection", hint: "Ctrl+click", run: () => toggle(c.id) },
    // A Watch device cannot change the checkout, so it is not offered.
    ...(app.readOnly
      ? []
      : [
          { label: "New branch from here...", separated: true, run: () => newBranch(app, base, c.id, shortId(c.id)) },
          { label: "New tag here...", run: () => app.store.set({ dialog: { kind: "newTag", checkout: base.checkout, commit: c.id } }) },
          { label: "Cherry-pick", run: () => void cherryPick(app, base, [c.id]).catch(failed) },
          ...(c.parents.length > 1 ? [] : [{ label: "Revert commit", run: () => void revertCommit(app, base, [c.id]).catch(failed) }]),
          ...(tab.ref || tab.path || filtered || c.id !== page.commits[0]!.id || c.parents.length !== 1
            ? []
            : [{ label: "Undo commit...", run: () => void undoLastCommit(app, base, (m) => app.store.set({ commitMessage: m })).catch((e) => app.say(errorText(e, app.machine))) }]),
          // Only the checkout's own log starts at HEAD, which the reset must still be at.
          ...(tab.ref || tab.path || filtered || c.id === page.commits[0]!.id ? [] : [{ label: "Reset branch to here...", run: () => resetTo(app, base, c.id, page.commits[0]!.id) }]),
          ...(tab.ref || tab.path || filtered || !rebaseRange(page.commits, c.id)
            ? []
            : [{ label: "Rebase the commits after this...", run: () => app.store.set({ dialog: { kind: "rebase", checkout: base.checkout, onto: c.id, head: page.commits[0]!.id, commits: rebaseRange(page.commits, c.id)! } }) }]),
          // The newest commit has the fault; this one is marked as without it.
          ...(tab.ref || c.id === page.commits[0]!.id
            ? []
            : [{ label: "Bisect from here as good", run: () => void startBisect(app, base, c.id).catch((e) => app.say(errorText(e, app.machine))) }]),
        ]),
  ];
  return (
    <div class="diff">
      {menu.node}
      <Announce text={said} />
      <div class="crumbs">{logHeading(tab)}</div>
      <LogBranchPick tab={tab} />
      {filters}
      {/* What a filter found is said, as the list changes out of sight of a screen reader. */}
      <Announce text={!filtered ? "" : page.commits.length === 0 ? "No commit matches." : `${plural(page.commits.length, "matching commit")}${page.next ? " so far" : ""}.`} />
      {page.commits.length === 0 && <Placeholder action={filtered ? { label: "Clear filters", run: () => setFilter({ author: "", text: "", path: "" }) } : undefined}>{filtered ? "No commit matches." : "No commits yet."}</Placeholder>}
      {picked.length > 0 && (
        <div class="log-picked" role="status">
          <span>{pickedText(picked.length, app.readOnly, hostHas(app, "compareCommits"))}</span>
          <Button small variant="link" onClick={() => setPicked([])}>
            Clear selection
          </Button>
        </div>
      )}
      <div class="diff-rows" role="list" ref={rows} onFocusIn={menu.hold}>
        {page.commits.map((c) => (
          <div role="listitem" class={picked.includes(c.id) ? "change is-selected" : "change"} key={c.id} data-menu-key={c.id} onContextMenu={(e) => menu.open(e, items(c))}>
            <div class="grow change-names">
              <button type="button" class="change-path" title={visible(c.subject)} data-commit={c.id} onClick={(e) => choose(e, c)}>
                {visible(c.subject)}
                {picked.includes(c.id) && <span class="sr">, selected</span>}
              </button>
              {tagged.get(c.id)?.map((t) => (
                <span key={t} class="tag-label" title={`Tag ${visible(t)}`}>
                  {visible(t)}
                </span>
              ))}
              <span class="list-line">
                {mergeMark(c)}
                {byline(c)} · <span title={c.id}>{shortId(c.id)}</span>
              </span>
            </div>
          </div>
        ))}
        {page.next && (
          <div class="change">
            <Button small busyLabel={more.busy ? "Loading..." : undefined} onClick={() => void loadMore()}>
              Load more
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}


/** Picks whose log to read: this checkout's, or a branch's, which opens as its own log. */
function LogBranchPick({ tab }: { tab: TabOf<"gitLog"> }) {
  const open = useOpen();
  const pick = (ref: string) => open({ kind: "gitLog", checkout: tab.checkout, ...(tab.path ? { path: tab.path } : {}), ...(ref ? { ref } : {}) });
  return <BranchPick label="Branch" value={tab.ref ?? ""} first="This folder" onPick={pick} />;
}

export function CommitTab({ tab }: { tab: TabOf<"commit"> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppPick("projectId");
  const [said, setSaid] = useState("");
  const shown = useLoad(() => app.transport.call("vcs.show", { projectId: projectId!, checkout: tab.checkout, commit: tab.commit }), [tab.checkout, tab.commit]);

  if (shown.error) return <ReadFailed load={shown} title="Cannot show the commit" />;
  const detail = shown.value;
  if (!detail) return <Waiting text="Opening..." load={shown} />;
  const rest = detail.body.slice(detail.subject.length).trim();
  return (
    <div class="diff">
      <Announce text={said} />
      <div class="crumbs">
        <span>{byline(detail)}</span>
        <span class="grow" />
        <Button small variant="link" onClick={() => void copyOrSay(detail.id, (t) => app.say(t)).then((ok) => ok && setSaid("Copied the commit id."))}>
          Copy id {shortId(detail.id)}
        </Button>
      </div>
      <div class="diff-rows">
        <div class="commit-message">
          <b>{visible(detail.subject)}</b>
          {rest && <pre class="output">{rest}</pre>}
        </div>
        <ChangedFiles
          files={detail.files}
          truncated={detail.truncated}
          none="This commit changed no files here."
          show={(f) => open({ kind: "diff", path: f.path, checkout: tab.checkout, commit: detail.id })}
          actions={(f) => (
            <Button small variant="link" label={`Compare ${visible(f.path)} at ${shortId(detail.id)} with the working copy`} onClick={() => open({ kind: "compareRef", path: f.path, checkout: tab.checkout, ref: detail.id })}>
              Compare with working copy
            </Button>
          )}
        />
      </div>
    </div>
  );
}
