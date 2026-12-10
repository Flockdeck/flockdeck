// The git log of a checkout, a branch or a file, and one commit's changed files.
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { Loading, copyItem, copyOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { byline, shortId } from "./model.ts";

type TabOf<K> = Extract<Tab, { kind: K }>;

export function GitLogTab({ tab }: { tab: TabOf<"gitLog"> }) {
  const app = useApp();
  const { projectId } = useAppState();
  const more = useAction();
  const menu = useMenu();
  const open = useOpen();
  const ask = (cursor?: string) =>
    app.transport.call("vcs.log", { projectId: projectId!, checkout: tab.checkout, ref: tab.ref, path: tab.path, cursor });
  const log = useLoad(() => ask(), [tab.checkout, tab.ref, tab.path], {
    follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && e.checkout === tab.checkout && again())],
  });

  if (log.error) return <Banner tone="error" title="Cannot show the git log">{log.error}</Banner>;
  const page = log.value;
  if (!page) return <Loading text="Loading the git log..." />;

  const loadMore = () =>
    more.attempt(async () => {
      const r = await ask(page.next);
      log.set({ ...r, commits: [...page.commits, ...r.commits] });
    });
  const show = (c: CommitInfo) => open({ kind: "commit", checkout: tab.checkout, commit: c.id });
  const items = (c: CommitInfo): MenuItem[] => [
    { label: "Show commit", run: () => show(c) },
    ...(tab.path ? [{ label: "Show diff of this file", run: () => open({ kind: "diff", path: tab.path!, checkout: tab.checkout, commit: c.id }) }] : []),
    copyItem("Copy commit id", c.id, (t) => app.say(t)),
  ];
  return (
    <div class="diff">
      {menu.node}
      <div class="crumbs">{tab.path ? `Commits that changed ${tab.path}` : tab.ref ? `Commits of ${tab.ref}` : "Commits of this checkout"}</div>
      {page.commits.length === 0 && <Placeholder>No commits yet.</Placeholder>}
      <div class="diff-rows" role="list">
        {page.commits.map((c) => (
          <div role="listitem" class="change" key={c.id} onContextMenu={(e) => menu.open(e, items(c))}>
            <div class="grow change-names">
              <button type="button" class="change-path" title={c.subject} onClick={() => show(c)}>
                {c.subject}
              </button>
              <span class="list-line">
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

const statusWord: Record<string, string> = { A: "added", M: "changed", D: "deleted", R: "renamed", C: "copied", T: "type changed" };

export function CommitTab({ tab }: { tab: TabOf<"commit"> }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppState();
  const shown = useLoad(() => app.transport.call("vcs.show", { projectId: projectId!, checkout: tab.checkout, commit: tab.commit }), [tab.checkout, tab.commit]);

  if (shown.error) return <Banner tone="error" title="Cannot show the commit">{shown.error}</Banner>;
  const detail = shown.value;
  if (!detail) return <Loading text="Opening..." />;
  const rest = detail.body.slice(detail.subject.length).trim();
  return (
    <div class="diff">
      <div class="crumbs">
        <span>{byline(detail)}</span>
        <span class="grow" />
        <Button small variant="link" onClick={() => void copyOrSay(detail.id, (t) => app.say(t))}>
          Copy id {shortId(detail.id)}
        </Button>
      </div>
      <div class="diff-rows">
        <div class="commit-message">
          <b>{detail.subject}</b>
          {rest && <pre class="output">{rest}</pre>}
        </div>
        {detail.files.length === 0 && <Placeholder>This commit changed no files here.</Placeholder>}
        {detail.files.map((f) => (
          <div class="change" key={f.path}>
            <div class="grow change-names">
              <button
                type="button"
                class="change-path"
                title={f.path}
                aria-label={`Show diff of ${f.path}`}
                onClick={() => open({ kind: "diff", path: f.path, checkout: tab.checkout, commit: detail.id })}
              >
                {f.path}
              </button>
              <span class="list-line">{f.from ? `${statusWord[f.status]} from ${f.from}` : (statusWord[f.status] ?? f.status)}</span>
            </div>
          </div>
        ))}
        {detail.truncated && <Placeholder>More files changed than are listed.</Placeholder>}
      </div>
    </div>
  );
}
