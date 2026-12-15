// The session's branch tab: what it did, with the branch's diff and merge a
// step away. Few windows open it, so it loads when it first shows.
import type { Session } from "../../../proto/ts/proto.ts";
import { Placeholder } from "../controls/Notes.tsx";
import { Loading } from "../app/bits.tsx";
import { useApp } from "../app/ctx.ts";
import { BranchSummaryView } from "../review/BranchSummary.tsx";
import { EditedFiles } from "./EditedFiles.tsx";
import { branchTitle, editedPath } from "./model.ts";
import { useSession } from "./SessionTab.tsx";

/**
 * Opens the diff of a file the session edited, once the window is in the
 * session's folder. A session in one repository of a project of several has
 * its paths below that repository's folder.
 */
function showDiff(app: ReturnType<typeof useApp>, s: Session, path: string): void {
  app.open({ kind: "diff", path: editedPath(app.state.checkout || app.project?.root || "", s.checkout, path), checkout: app.state.checkout });
}

/** What the session did on its branch, with the branch's diff and merge a step away. */
export function SessionBranch({ sessionId }: { sessionId: string }) {
  const app = useApp();
  const s = useSession(sessionId);
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  // The diff and merge tabs are of the open project, which becomes the session's.
  const go = (then: () => void) => () => app.toSessionFolder(s, then);
  const links = [
    // The diff and the merge read the merge preview, which is an owner's.
    ...(app.watchOnly
      ? []
      : [
          { label: "Review", run: go(() => app.showReview(s.checkout)) },
          { label: "Merge...", run: go(() => app.open({ kind: "merge", checkout: s.checkout })) },
        ]),
  ];
  return (
    <div class="page">
      <h2 class="page-title">{branchTitle(s)}</h2>
      <BranchSummaryView
        projectId={s.projectId}
        checkout={s.checkout}
        links={links}
        level={3}
        showFile={app.watchOnly ? undefined : (path) => go(() => app.showReview(s.checkout, path))()}
      />
      <EditedFiles session={s} level={3} show={(f) => go(() => showDiff(app, s, f))()} />
    </div>
  );
}
