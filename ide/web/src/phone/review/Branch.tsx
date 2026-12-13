// A session's branch on the phone: what it did, the files it edited, and in a
// worktree of its own, its merge card. Its code loads when it first opens.
import type { Session } from "../../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { BranchSummaryView } from "../../review/BranchSummary.tsx";
import { MergeCard } from "../../review/merge/MergeCard.tsx";
import { EditedFiles } from "../../sessions/EditedFiles.tsx";
import { worktreeName } from "../../team/model.ts";

/**
 * at: the worktree shown; set: a worktree set's worktrees, each a way to
 * another. review opens Review on the folder, at a file if given.
 */
export function Branch(p: {
  session: Session;
  at: string;
  set: string[];
  onBranch: (worktree: string) => void;
  review: (checkout: string, file?: string) => void;
  /** Opens the branch's diff on Review at the file, by its path from the top of the repository. */
  reviewDiff: (checkout: string, file: string) => void;
  onBack: () => void;
}) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const { session: s, at } = p;
  // A session in a worktree set shows one repository's worktree at a time, with the way to the others.
  const others = p.set.filter((w) => w !== at).map((w) => ({ label: `Branch of ${worktreeName(s.checkout, w)}`, run: () => p.onBranch(w) }));
  return (
    <div class="phone-page">
      <BranchSummaryView projectId={s.projectId} checkout={at} level={2} showFile={app.watchOnly || at === "" ? undefined : (f) => p.reviewDiff(at, f)} links={[{ label: "Review", run: () => p.review(at) }, ...others, { label: "Back to sessions", run: p.onBack }]} />
      <EditedFiles session={s} level={2} show={(f) => p.review(at, f)} />
      {/* A session in a worktree of its own merges from here, as from Review. */}
      {at !== "" && s.projectId === projectId && <MergeCard checkout={at} />}
    </div>
  );
}
