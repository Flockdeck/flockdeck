// The log of a checkout, a branch or a file, and one commit's changed files.
import { useEffect, useState } from "preact/hooks";
import type { CommitDetail, CommitInfo } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading, copyOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { byline, shortId } from "./model.ts";

type TabOf<K> = Extract<Tab, { kind: K }>;

interface Page {
  commits: CommitInfo[];
  next?: string | undefined;
}

export function HistoryTab({ tab }: { tab: TabOf<"history"> }) {
  const app = useApp();
  const { projectId, conn } = useAppState();
  const [page, setPage] = useState<Page | { error: string }>();
  const [more, setMore] = useState(false);
  const menu = useMenu();
  const ask = (cursor?: string) =>
    app.transport.call("vcs.log", { projectId: projectId!, checkout: tab.checkout, ref: tab.ref, path: tab.path, cursor });

  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    const read = () =>
      ask().then(
        (r) => current && setPage(r),
        (e: Error) => current && setPage({ error: e.message }),
      );
    void read();
    const off = app.transport.on("vcs.changed", (e) => e.projectId === projectId && e.checkout === tab.checkout && void read());
    return () => {
      current = false;
      off();
    };
  }, [tab.checkout, tab.ref, tab.path, conn.status]);

  if (!page) return <Loading text="Loading history..." />;
  if ("error" in page) return <Banner tone="error" title="Cannot show the history">{page.error}</Banner>;

  const loadMore = async () => {
    setMore(true);
    await app.attempt(async () => {
      const r = await ask(page.next);
      setPage({ commits: [...page.commits, ...r.commits], next: r.next });
    });
    setMore(false);
  };
  const open = (c: CommitInfo) => app.open({ kind: "commit", checkout: tab.checkout, commit: c.id });
  const items = (c: CommitInfo): MenuItem[] => [
    { label: "Show commit", run: () => open(c) },
    ...(tab.path ? [{ label: "Show diff of this file", run: () => app.open({ kind: "diff", path: tab.path!, checkout: tab.checkout, commit: c.id }) }] : []),
    { label: "Copy commit id", separated: true, run: () => void copyOrSay(c.id, (t) => app.say(t)) },
  ];
  return (
    <div class="diff history">
      {menu.node}
      <div class="crumbs">{tab.path ? `Commits that changed ${tab.path}` : tab.ref ? `Commits of ${tab.ref}` : "Commits of this checkout"}</div>
      {page.commits.length === 0 && <Placeholder>No commits yet.</Placeholder>}
      <div class="diff-rows" role="list">
        {page.commits.map((c) => (
          <div role="listitem" class="change history-row" key={c.id} onContextMenu={(e) => menu.open(e, items(c))}>
            <div class="grow change-names">
              <button type="button" class="change-path" title={c.subject} onClick={() => open(c)}>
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
            <Button small busyLabel={more ? "Loading..." : undefined} onClick={() => void loadMore()}>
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
  const { projectId, conn } = useAppState();
  const [detail, setDetail] = useState<CommitDetail | { error: string }>();
  useEffect(() => {
    if (conn.status !== "connected") return;
    let current = true;
    app.transport.call("vcs.show", { projectId: projectId!, checkout: tab.checkout, commit: tab.commit }).then(
      (r) => current && setDetail(r),
      (e: Error) => current && setDetail({ error: e.message }),
    );
    return () => {
      current = false;
    };
  }, [tab.checkout, tab.commit, conn.status]);

  if (!detail) return <Loading text="Opening..." />;
  if ("error" in detail) return <Banner tone="error" title="Cannot show the commit">{detail.error}</Banner>;
  const rest = detail.body.slice(detail.subject.length).trim();
  return (
    <div class="diff history">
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
                onClick={() => app.open({ kind: "diff", path: f.path, checkout: tab.checkout, commit: detail.id })}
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
