// The editor groups side by side, each with its tab strip and the open tab's body.
import { Fragment } from "preact";
import { useRef } from "preact/hooks";
import { Button } from "../controls/index.ts";
import { Splitter } from "./bits.tsx";
import { useApp, useAppPick } from "./ctx.ts";
import { useKeys } from "./keyLabels.ts";
import { activeTab, groupsAllowed, tabId, type Group, type Tab } from "./layout.ts";
import { fitGroups } from "./tabMoves.ts";
import { useSelect } from "./store.ts";
import { useUnsaved } from "../files/held.ts";
import { severalRepos } from "../repos/repos.ts";
import { plural } from "./text.ts";
import { notGitText } from "../sessions/model.ts";
import type { Repo } from "../../../proto/ts/proto.ts";
import { GroupTab, MergedTab, panelDomId, TabHeading, TabRow, tabDomId } from "./TabStrip.tsx";
import { ClaudeBlockerBanner } from "../claude/ClaudeBlocker.tsx";
import { useLoad } from "./load.ts";
import { CompareTab, FileTab } from "../files/FileTabs.tsx";
import { lazy } from "./lazy.tsx";
import { SessionInfo, SessionTab } from "../sessions/SessionTab.tsx";
// Review is also a tool window, so its code is there from the start.
import { ConversationTab, SessionBranch, NewSession, WhatsNewView, BranchDiff, CommitTab, ExternalTab, CompareBranchesTab, CompareFilesTab, CompareFoldersTab, CompareRefTab, CompareTreeTab, CompareCommitsTab, ConflictTab, LineHistoryTab, FileAtTab, DiffTab, FileHistory, FolderHistory, GitLogTab, LogTab, MergeTab, StashesTab, TeamTab } from "./views.ts";
import { PaneSlot } from "../dock/Panes.tsx";
import { OwnerButton } from "./owner.tsx";

// Shown only until Claude Code is signed in.
const SignInTerminal = lazy(() => import("../claude/SignIn.tsx").then((m) => m.SignInTerminal));
const SignInHelp = lazy(() => import("../claude/SignIn.tsx").then((m) => m.SignInHelp));
const ProjectsTab = lazy(() => import("../projects/ProjectsTab.tsx").then((m) => m.ProjectsTab));

// The narrowest an editor group can be dragged to, in px.
const minGroup = 360;

// The views of files and of git that draw no heading of their own; the tab's
// title heads them for a screen reader.
const untitled = new Set<Tab["kind"]>(["file", "diff", "compare", "compareRef", "fileAt", "external", "compareTree", "compareCommits", "compareBranches", "compareFiles", "compareFolders", "lineHistory", "gitLog", "commit", "stashes", "history", "folderHistory", "conflict"]);

function TabBody({ tab }: { tab: Tab }) {
  switch (tab.kind) {
    case "file":
      return <FileTab tab={tab} />;
    case "diff":
      return <DiffTab key={tabId(tab)} tab={tab} />;
    case "compare":
      return <CompareTab tab={tab} />;
    case "compareRef":
      return <CompareRefTab key={tabId(tab)} tab={tab} />;
    case "fileAt":
      return <FileAtTab key={tabId(tab)} tab={tab} />;
    case "external":
      return <ExternalTab key={tabId(tab)} tab={tab} />;
    case "compareTree":
      return <CompareTreeTab key={tabId(tab)} tab={tab} />;
    case "compareCommits":
      return <CompareCommitsTab key={tabId(tab)} tab={tab} />;
    case "compareBranches":
      return <CompareBranchesTab key={tabId(tab)} tab={tab} />;
    case "compareFiles":
      return <CompareFilesTab key={tabId(tab)} tab={tab} />;
    case "compareFolders":
      return <CompareFoldersTab key={tabId(tab)} tab={tab} />;
    case "lineHistory":
      return <LineHistoryTab key={tabId(tab)} tab={tab} />;
    case "gitLog":
      return <GitLogTab key={tabId(tab)} tab={tab} />;
    case "commit":
      return <CommitTab key={tabId(tab)} tab={tab} />;
    case "stashes":
      return <StashesTab key={tabId(tab)} checkout={tab.checkout} />;
    case "history":
      return <FileHistory key={tabId(tab)} tab={tab} />;
    case "folderHistory":
      return <FolderHistory key={tabId(tab)} tab={tab} />;
    case "conflict":
      return <ConflictTab key={tabId(tab)} tab={tab} />;
    case "session":
      return <SessionTab key={tab.sessionId} sessionId={tab.sessionId} />;
    case "sessionInfo":
      return <SessionInfo key={tab.sessionId} sessionId={tab.sessionId} />;
    case "branchSummary":
      return <SessionBranch key={tab.sessionId} sessionId={tab.sessionId} />;
    case "conversation":
      return <ConversationTab key={tabId(tab)} projectId={tab.projectId} conversationId={tab.conversationId} find={tab.find} />;
    case "newSession":
      return <NewSession checkout={tab.checkout} />;
    case "projects":
      return <ProjectsTab />;
    case "signin":
      return <SignInTerminal />;
    case "signinHelp":
      return <SignInHelp />;
    case "whatsNew":
      return <WhatsNewView />;
    // Panes, which keep their state when moved, are drawn by PaneLayer.
    case "trees":
    case "runs":
    case "settings":
    case "replace":
    case "pane":
      return <PaneSlot pane={tab.kind === "pane" ? tab.pane : tab.kind} />;
    case "team":
      return <TeamTab />;
    case "review":
      return <BranchDiff key={tabId(tab)} checkout={tab.checkout} />;
    case "merge":
      return <MergeTab key={tabId(tab)} checkout={tab.checkout} />;
    case "log":
      return <LogTab />;
  }
}

/** What a new session in this folder gets, by what the folder is; "" while it is read. */
export function folderKindText(status: unknown, repos: readonly Repo[] | undefined): string {
  if (severalRepos(repos)) return `This folder holds ${plural(repos.length, "repository", "repositories")}. A new session works on its own branch of the one you pick.`;
  if (status === "nogit") return notGitText;
  if (typeof status === "object") return "A new session gets its own branch and worktree, so sessions do not overwrite each other.";
  return "";
}

function NoSessions() {
  const app = useApp();
  const { status, repos } = useAppPick("projectId", "conn", "projects", "status", "repos");
  const none = useSelect(app.store, (st) => !(st.sessions ?? []).some((s) => s.projectId === st.projectId));
  const keys = useKeys();
  // A project with no sessions offers Resume only when it has a conversation to resume.
  const projectId = app.state.projectId;
  const earlier = useLoad(() => app.transport.call("sessions.listEarlier", { projectId: projectId! }).then((r) => r.conversations.length), [projectId, none], {
    skip: !none || !projectId || app.watchOnly,
  });
  const resumes = !none || (earlier.value ?? 0) > 0;
  return (
    <div class="centre">
      <b>{none ? `No sessions in ${app.project?.name}` : "No tab is open"}</b>
      <span class="muted">{resumes ? "Start Claude, resume an earlier conversation, or open a file." : "Start Claude, or open a file."}</span>
      {/* What the folder is decides what a new session can be given. */}
      {none && <span class="muted">{folderKindText(status, repos)}</span>}
      {/* A first session would fail: what stops it, and its fix, come first. */}
      {none && <ClaudeBlockerBanner />}
      <div class="actions">
        <OwnerButton
          variant="primary"
          onClick={() => app.open({ kind: "newSession" })}
        >
          New session
        </OwnerButton>
        {resumes && <Button onClick={() => app.showTool("sessions", false)}>Resume</Button>}
        <Button onClick={() => app.store.set({ command: { chip: "Files" } })}>Go to file {keys("commandBox")}</Button>
      </div>
      <span class="muted">F1 lists the keyboard shortcuts.</span>
    </div>
  );
}

export function EditorArea() {
  const app = useApp();
  const { layout, width } = useAppPick("layout", "width");
  useUnsaved(); // dirty marks on tabs
  const area = useRef<HTMLElement>(null);
  // Groups past the room the width has are drawn as one, as in a narrow window.
  const fit = fitGroups(layout, groupsAllowed(width));
  const shown = fit.layout;
  const isMerged = (i: number) => i >= fit.merged;
  // Said on the merged group when the window has room for more than one, so
  // the tabs that moved there are not taken for that group's own.
  const mergedCount = layout.groups.length - fit.merged;
  const mergedNote = groupsAllowed(width) > 1 && mergedCount > 1 ? `${mergedCount} groups merged` : undefined;

  // Measured on the groups as drawn. A change to the merged group is spread
  // over the groups in it, in proportion.
  const drag = (i: number, delta: number) => {
    const total = area.current!.clientWidth;
    const sum = shown.ratios.reduce((a, b) => a + b, 0);
    const px = shown.ratios.map((r) => (r / sum) * total);
    const d = Math.max(minGroup - px[i]!, Math.min(delta, px[i + 1]! - minGroup));
    if (!Number.isFinite(d) || total < minGroup * px.length) return;
    const by = (d / total) * sum;
    const ratios = [...layout.ratios];
    ratios[i]! += by;
    if (i + 1 < fit.merged) ratios[i + 1]! -= by;
    else {
      const was = shown.ratios[i + 1]!;
      for (let j = i + 1; j < ratios.length; j++) ratios[j]! *= (was - by) / was;
    }
    app.setLayout({ ...layout, ratios });
  };

  // A tab of the merged strip is focused in the group that really holds it.
  const select = (tab: Tab) => {
    const id = tabId(tab);
    const g = layout.groups.findIndex((x) => x.tabs.some((t) => tabId(t) === id));
    app.focus(g, layout.groups[g]!.tabs.findIndex((t) => tabId(t) === id));
  };

  const body = (g: Group) => {
    const tab = activeTab(g);
    if (!tab) return <NoSessions />;
    return (
      <>
        {untitled.has(tab.kind) && <TabHeading tab={tab} />}
        <TabBody tab={tab} />
      </>
    );
  };

  return (
    <main class="groups" ref={area}>
      {shown.groups.map((g, i) => (
        <Fragment key={i}>
          {i > 0 && (
            <Splitter
              axis="x"
              label="Editor group width"
              // The share of the editor area that the group on its left has.
              now={(100 * (layout.ratios[i - 1] ?? 1)) / (layout.ratios.reduce((a, b) => a + b, 0) || 1)}
              min={0}
              max={100}
              onDrag={(d) => drag(i - 1, d)}
            />
          )}
          <section
            class={i === shown.focused ? "group is-focused" : "group"}
            aria-label={layout.groups.length > 1 ? `Editor group ${i + 1}` : "Editor"}
            style={{ flexGrow: shown.ratios[i] ?? 1 }}
            onFocusCapture={() => !isMerged(i) && app.focus(i)}
            onPointerDownCapture={() => !isMerged(i) && app.focus(i)}
          >
            {g.tabs.length > 0 && (
              <TabRow
                tabs={g.tabs}
                onSelect={(tab) => (isMerged(i) ? select(tab) : app.focus(i, g.tabs.indexOf(tab)))}
                note={
                  isMerged(i) &&
                  mergedNote && (
                    <span
                      class="tabs-note"
                      title={`The window is too narrow to show ${layout.groups.length} editor groups side by side. Widen it to see them again.`}
                    >
                      {mergedNote}
                    </span>
                  )
                }
              >
                  {g.tabs.map((tab, index) =>
                    isMerged(i) ? (
                      <div key={tabId(tab)} role="none" onClickCapture={() => select(tab)}>
                        <MergedTab tab={tab} selected={index === g.active} strip={g.tabs} />
                      </div>
                    ) : (
                      <GroupTab key={tabId(tab)} tab={tab} group={i} index={index} selected={index === g.active} focused={i === shown.focused} />
                    ),
                  )}
              </TabRow>
            )}
            <div
              class="group-body"
              id={panelDomId(i)}
              role={g.tabs.length > 0 ? "tabpanel" : undefined}
              // A merged strip's tabs belong to other groups, so its panel is named by its title.
              aria-labelledby={g.tabs.length > 0 && !isMerged(i) ? tabDomId(i, g.active) : undefined}
              aria-label={g.tabs.length > 0 && isMerged(i) ? "Editor" : undefined}
            >
              {body(g)}
            </div>
          </section>
        </Fragment>
      ))}
    </main>
  );
}
