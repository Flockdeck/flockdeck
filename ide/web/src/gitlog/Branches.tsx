// The Branches popup: the checkout's local and remote branches, and what can
// be done with one. A branch is picked from the list, and its actions show
// under it.
import { hostHas } from "../app/hostcaps.ts";
import { useState } from "preact/hooks";
import type { LocalBranch, RefList, Tag } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Input, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { baseOf } from "../files/paths.ts";
import { useOpen } from "../app/open.ts";
import { branchActions, type BranchWindow, type Picked } from "./branchops.ts";
import { visible } from "../app/text.ts";
import { shortId } from "./model.ts";
import { tagActions } from "./tagops.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ReadFailed, Waiting } from "../app/ReadFailed.tsx";

export function BranchesDialog({ close }: { close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId", "checkout", "repos", "repo");
  // In a project folder that holds repositories, the one picked.
  const checkout = app.gitCheckout();
  const refs = useLoad(() => app.transport.call("vcs.refs", { projectId: projectId!, checkout }), [projectId, checkout]);
  const [filter, setFilter] = useState("");
  const [picked, setPicked] = useState<Picked>();
  const action = useAction();
  // What an action opens goes where this popup's opener puts it: on the
  // phone, its own screen.
  const open = useOpen();
  const w: BranchWindow = { transport: app.transport, store: app.store, open, say: (text, action) => app.say(text, action), refreshStatus: () => app.refreshStatus() };

  const list = refs.value;
  const base = { projectId: projectId!, checkout };
  const tag = picked?.tag ? list?.tags.find((t) => t.name === picked.name) : undefined;
  const actions = !list || !picked ? [] : tag ? tagActions(w, base, tag, hostHas(app, "restoreDropped")) : picked.tag ? [] : branchActions(w, base, list, picked, close);
  return (
    <Dialog title="Branches" onCancel={close} actions={<Button onClick={close}>Close</Button>}>
      <ReadFailed load={refs} />
      {!list && !refs.error && <Waiting text="Loading branches..." load={refs} />}
      {list && (
        <>
          <Input label="Filter" query value={filter} onInput={setFilter} />
          <BranchRows list={list} filter={filter} clear={() => setFilter("")} picked={picked} onPick={setPicked} />
          {picked && (
            <div class="branch-actions" role="group" aria-label={`Actions for ${visible(picked.name)}`}>
              {actions.map((a) => {
                const Do = a.read ? Button : OwnerButton;
                return (
                  <Do key={a.label} small variant={a.danger ? "danger" : undefined} disabledReason={action.busy ? "Working..." : undefined} onClick={() => void action.run(a.run)}>
                    {a.label}
                  </Do>
                );
              })}
            </div>
          )}
          {action.error && <ErrorText>{action.error}</ErrorText>}
        </>
      )}
    </Dialog>
  );
}

function BranchRows(p: { list: RefList; filter: string; clear: () => void; picked: Picked | undefined; onPick: (b: Picked) => void }) {
  const wanted = (name: string) => name.toLowerCase().includes(p.filter.trim().toLowerCase());
  const local = p.list.local.filter((b) => wanted(b.name));
  const remote = p.list.remote.filter(wanted);
  const tags = p.list.tags.filter((t) => wanted(t.name));
  const row = (b: Picked, label: string, note: string) => {
    const on = p.picked?.name === b.name && p.picked.remote === b.remote && !!p.picked.tag === !!b.tag;
    return (
      <div class="change" key={(b.tag ? "t:" : b.remote ? "r:" : "l:") + b.name}>
        <div class="grow change-names">
          <button type="button" class="change-path" aria-pressed={on} onClick={() => p.onPick(b)}>
            {label}
          </button>
          {note && <span class="list-line">{note}</span>}
        </div>
      </div>
    );
  };
  const filtered = p.filter.trim() !== "";
  if (filtered && local.length + remote.length + tags.length === 0)
    return <Placeholder action={{ label: "Clear filter", run: p.clear }}>No branch or tag matches.</Placeholder>;
  return (
    <div class="diff-rows branch-list">
      <b>Local</b>
      {local.length === 0 && <Placeholder>{filtered ? "No local branch matches." : "No local branches."}</Placeholder>}
      {local.map((b) => row({ name: b.name, remote: false }, visible(b.name), localNote(b, p.list.current)))}
      <b>Remote</b>
      {remote.length === 0 && <Placeholder>{filtered ? "No remote branch matches." : "No remote branches."}</Placeholder>}
      {remote.map((name) => row({ name, remote: true }, visible(name), ""))}
      <b>Tags</b>
      {tags.length === 0 && <Placeholder>{filtered ? "No tag matches." : "No tags."}</Placeholder>}
      {tags.map((t) => row({ name: t.name, remote: false, tag: true }, visible(t.name), tagNote(t)))}
      {p.list.moreTags && <Placeholder>Only the newest {p.list.tags.length} tags are listed.</Placeholder>}
    </div>
  );
}

/** What a tag's row says under its name. */
const tagNote = (t: Tag) => `on ${shortId(t.commit)}` + (t.annotated ? `, ${visible(t.subject ?? "")}` : "");

/** What a local branch's row says under its name. */
export function localNote(b: LocalBranch, current: string): string {
  const parts = [];
  if (b.name === current) parts.push("checked out here");
  else if (b.worktree) parts.push(`checked out in ${visible(baseOf(b.worktree))}`);
  if (b.upstream) parts.push(`tracks ${visible(b.upstream)}`);
  if (!b.merged) parts.push(`not merged into ${current ? visible(current) : "HEAD"}`);
  return parts.join(", ");
}
