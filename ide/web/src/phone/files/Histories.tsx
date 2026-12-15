// A file's local history and git history on the phone, through the desk's own
// views. What they link to (a commit, a diff) opens on top, and Back returns.
// Restoring a version is for owners; the history view says so to the rest.
import { useEffect, useRef, useState } from "preact/hooks";
import { useApp } from "../../app/ctx.ts";
import type { Tab } from "../../app/layout.ts";
import { Opener } from "../../app/open.ts";
import { Button } from "../../controls/index.ts";
import { CommitTab, CompareBranchesTab, CompareCommitsTab, CompareRefTab, ConflictTab, DiffTab, FileHistory, GitLogTab } from "../../app/views.ts";

/** The views a phone shows here. */
export type HistoryView = Extract<Tab, { kind: "history" | "gitLog" | "commit" | "diff" | "compareRef" | "compareCommits" | "compareBranches" | "conflict" }>;

const isHistoryView = (t: Tab): t is HistoryView =>
  t.kind === "history" || t.kind === "gitLog" || t.kind === "commit" || t.kind === "diff" || t.kind === "compareRef" || t.kind === "compareCommits" || t.kind === "compareBranches" || t.kind === "conflict";

export function Histories(p: { first: HistoryView; onClose: () => void; onOpenFile: (path: string) => void; back?: string }) {
  const app = useApp();
  const [stack, setStack] = useState<HistoryView[]>([p.first]);
  const top = stack[stack.length - 1]!;
  const open = (t: Tab) => {
    // A branch picked for a comparison takes the place of the one before.
    if ((t.kind === "compareRef" && top.kind === "compareRef" && t.path === top.path) || (t.kind === "compareBranches" && top.kind === "compareBranches")) setStack((s) => [...s.slice(0, -1), t]);
    else if (isHistoryView(t)) setStack((s) => [...s, t]);
    else if (t.kind === "file") p.onOpenFile(t.path);
    else app.say("That opens on the desktop.");
  };
  const back = () => (stack.length > 1 ? setStack((s) => s.slice(0, -1)) : p.onClose());
  // Each view replaces the one before, with the button that opened it: Back,
  // at the top of the new view, takes the focus.
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => bar.current?.querySelector("button")?.focus(), [stack.length]);
  return (
    <div class="phone-histories">
      <div class="phone-histories-bar" ref={bar}>
        <Button small variant="link" onClick={back}>
          {stack.length > 1 ? "Back" : (p.back ?? "Back to the file")}
        </Button>
      </div>
      <Opener.Provider value={open}>
        {top.kind === "history" ? (
          <FileHistory tab={top} />
        ) : top.kind === "gitLog" ? (
          <GitLogTab tab={top} />
        ) : top.kind === "commit" ? (
          <CommitTab tab={top} />
        ) : top.kind === "compareRef" ? (
          <CompareRefTab tab={top} />
        ) : top.kind === "compareCommits" ? (
          <CompareCommitsTab tab={top} />
        ) : top.kind === "compareBranches" ? (
          <CompareBranchesTab tab={top} />
        ) : top.kind === "conflict" ? (
          // Resolved, the conflict has nothing more to show.
          <ConflictTab tab={top} onResolved={back} />
        ) : (
          <DiffTab tab={top} />
        )}
      </Opener.Provider>
    </div>
  );
}
