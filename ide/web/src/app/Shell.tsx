// The window: toolbar, stripe, tool window, editor groups, dock and status bar.
import { Fragment } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { Banner, Button, Chip, Logo, Placeholder, StripeButton, Tab as TabControl } from "../controls/index.ts";
import { toggleDockWithFocus } from "./dockfocus.ts";
import { Loading, Splitter, useMenu, type MenuItem } from "./bits.tsx";
import type { Controller } from "./controller.ts";
import { isMac, useApp, useAppState, useWindow, useKeys } from "./ctx.ts";
import { Cutover } from "./Cutover.tsx";
import { SignInHelp, SignInTerminal } from "../claude/SignIn.tsx";
import { setupStep } from "../claude/setup.ts";
import { activeTab, fitGroups, groupsAllowed, tabId, type Group, type Tab, isSmall } from "./layout.ts";
import { Dialogs, Disconnected, Toast } from "./Overlays.tsx";
import { actionFor, doubleShift, type Focus } from "./shortcuts.ts";
import { useStore } from "./store.ts";
import { ChangesTool, DiffTab } from "../changes/Changes.tsx";
import { CompareTab, FileTab } from "../files/FileTabs.tsx";
import { FileHistory, FolderHistory } from "../history/HistoryTab.tsx";
import { FileTree } from "../files/Tree.tsx";
import { fileKey, isDirty } from "../files/buffers.ts";
import { baseOf } from "../files/ops.ts";
import { LanguageStatus, ResultsDock } from "../editor/lsp/Results.tsx";
import { FirstOpen, ProjectsTab } from "../projects/ProjectsTab.tsx";
import { CommandBox } from "../search/CommandBox.tsx";
import { DevicesButton } from "../devices/Devices.tsx";
import { NotificationsButton } from "../notify/Notifications.tsx";
import { RemoteChip, RemoteContext, Sealed, ViewOnly } from "../devices/Remote.tsx";
import { NeedsYou, SessionsTool } from "../sessions/Sessions.tsx";
import { SessionInfo, SessionTab } from "../sessions/SessionTab.tsx";
import { NewSession } from "../sessions/new/NewSession.tsx";
import { sessionMenu } from "../sessions/actions.ts";
import { waiting, checkoutName } from "../sessions/model.ts";
import { Trees } from "../trees/Trees.tsx";
import { ConflictTab } from "../conflict/ConflictTab.tsx";
import { TeamTab, TeamTool } from "../team/TeamTab.tsx";
import { BranchDiff, MergeTab, ReviewTool } from "../review/Review.tsx";
import { ReplaceTab } from "../search/Replace.tsx";
import { reviewTitle } from "../review/model.ts";
import { CommitTab, GitLogTab } from "../gitlog/GitLog.tsx";
import { fileHistoryItems, gitLogTitle, shortId } from "../gitlog/model.ts";
import { SpawnAsk } from "../team/SpawnAsk.tsx";
import { shared } from "../trees/model.ts";
import { UsageButton } from "../usage/Usage.tsx";
import { Dock } from "../term/TerminalView.tsx";
import { LogTab } from "../settings/Help.tsx";
import { SettingsTab } from "../settings/Settings.tsx";
import { plural } from "./text.ts";

// Sizes in px. The tool window's width until it is dragged,
const toolWidths = { medium: 220, review: 300, sessions: 320, other: 262 };
// and the smallest an editor group and the dock can be dragged to.
const minGroup = 360;
const minDock = 96;
const maxDockShare = 0.6; // of the window's height
// "Retry" stays disabled this long, in milliseconds.
const retryHold = 3000;

function useShortcuts() {
  const app = useApp();
  useWindow(app);
  useEffect(() => {
    const twice = doubleShift();
    const mac = isMac();
    const onKey = (e: KeyboardEvent) => {
      if (app.state.recording) return;
      if (twice(e, e.timeStamp)) {
        app.store.set({ command: { chip: "Everything" } });
        return;
      }
      const target = e.target as HTMLElement;
      const focus: Focus = target.closest?.(".term") ? "terminal" : target.closest?.("[data-editor]") ? "editor" : "other";
      const action = actionFor(e, focus, mac, app.state.settings.shortcuts);
      if (!action) return;
      // Overlays and fields handle their own Esc.
      if (action.type === "escape") {
        if (app.state.width === "narrow" && app.state.tool) app.store.set({ tool: undefined });
        return;
      }
      // A modal dialog owns the keyboard.
      if (app.state.dialog || app.state.conn.status !== "connected") return void e.preventDefault();
      e.preventDefault();
      e.stopPropagation();
      if (action.type === "commandBox") app.store.set({ command: { chip: "Everything" } });
      else if (action.type === "dock") void toggleDockWithFocus(app);
      else if (action.type === "waiting") app.nextWaiting(action.step);
      else if (action.type === "help") app.store.set({ dialog: { kind: "help" } });
      else if (action.type === "replace") {
        if (!app.readOnly) app.open({ kind: "replace" });
      }
      else if (action.type === "save") {
        const tab = app.activeTab();
        if (tab?.kind === "file") void app.buffers.save(fileKey(app.fileRef(tab)));
      } else if (action.tool === "worktrees") app.open({ kind: "trees" });
      else if (action.tool === "team") app.showTeam();
      else if (action.tool === "files" || action.tool === "sessions" || action.tool === "changes") app.showTool(action.tool);
    };
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("keydown", onKey, true);
    };
  }, []);
}

function Toolbar() {
  const app = useApp();
  const { projects = [], status, projectId } = useAppState();
  const menu = useMenu();
  const project = app.project;
  const keys = useKeys();
  const git = typeof status === "object" ? status : undefined;
  const projectMenu: MenuItem[] = [
    ...projects.map((p) => {
      const n = (app.state.sessions ?? []).filter((s) => s.projectId === p.id && s.state !== "exited").length;
      const hint = p.id === projectId ? "current" : n ? plural(n, "session") : undefined;
      return { label: p.name, hint, run: () => app.switchProject(p.id) };
    }),
    { label: "Open folder...", run: () => app.open({ kind: "projects" }), separated: true },
    { label: "Team and roles...", run: () => app.open({ kind: "team" }) },
    { label: "Claude and API keys...", run: () => app.openSettings("claude") },
  ];
  const branchMenu = () =>
    git
      ? [
          { label: `${app.project?.name} (project folder)`, run: () => app.setCheckout("") },
          { label: "Worktrees...", run: () => app.open({ kind: "trees" }) },
          // Other checkouts are the ones sessions work in. It never runs git checkout.
          ...[...new Set((app.state.sessions ?? []).filter((s) => s.projectId === projectId && s.checkout && s.checkout !== project?.root).map((s) => s.checkout))].map(
            (path) => ({ label: checkoutName({ checkout: path }), run: () => app.setCheckout(path) }),
          ),
        ]
      : [];
  return (
    <header class="toolbar">
      <Logo />
      <h1 class="sr">Flockdeck</h1>
      {project && (
        <span onClickCapture={(e) => menu.open(e, projectMenu)}>
          <Chip>
            <b>{project.name}</b> ▾
          </Chip>
        </span>
      )}
      {!project && <Chip>No project</Chip>}
      {git && (
        <span onClickCapture={(e) => menu.open(e, branchMenu())}>
          <Chip>{git.checkout.branch} ▾</Chip>
        </span>
      )}
      <span class="grow" />
      <button type="button" class="search-field" onClick={() => app.store.set({ command: { chip: "Everything" } })}>
        <span class="ellipsis">Go to file, symbol, session or action</span>
        <span class="muted">{keys("commandBox")}</span>
      </button>
      <span class="grow" />
      {project && <UsageButton />}
      <RemoteChip />
      {project && (
        <Chip disabled={app.readOnly} onClick={() => app.open({ kind: "newSession" })}>
          + New session
        </Chip>
      )}
      {menu.node}
    </header>
  );
}

function Stripe() {
  const app = useApp();
  const { tool, sessions = [], dockOpen, dockView, projectId } = useAppState();
  const count = projectId ? waiting(sessions).length : 0;
  const keys = useKeys();
  const front = app.activeTab()?.kind;
  return (
    <nav class="stripe-bar" aria-label="Tool windows">
      <StripeButton icon="files" name="Files" shortcut={keys("files")} active={tool === "files"} onClick={() => app.showTool("files")} />
      <StripeButton
        icon="sessions"
        name="Sessions"
        shortcut={keys("sessions")}
        badge={count || undefined}
        active={tool === "sessions" || tool === "needs"}
        onClick={() => app.showTool("sessions")}
      />
      <StripeButton icon="changes" name="Changes" shortcut={keys("changes")} active={tool === "changes" || tool === "review"} onClick={() => app.showTool("changes")} />
      <StripeButton icon="trees" name="Worktrees" shortcut={keys("worktrees")} active={front === "trees"} onClick={() => app.open({ kind: "trees" })} />
      <StripeButton icon="team" name="Team" shortcut={keys("team")} active={front === "team" || tool === "team"} onClick={() => app.showTeam()} />
      <span class="grow" />
      <StripeButton icon="settings" name="Settings" active={front === "settings"} onClick={() => app.openSettings()} />
      <StripeButton icon="terminal" name="Terminal" shortcut={keys("dock")} active={dockOpen && dockView === "terminal"} onClick={() => void toggleDockWithFocus(app)} />
    </nav>
  );
}

function ToolWindow() {
  const app = useApp();
  const { tool, toolWidth, width } = useAppState();
  const box = useRef<HTMLElement>(null);
  const narrow = isSmall(width);
  useEffect(() => {
    if (!narrow || !tool) return;
    // Over the editor: focus moves in, a click outside closes it.
    const opener = document.activeElement as HTMLElement | null;
    box.current?.querySelector<HTMLElement>("button:enabled")?.focus();
    const outside = (e: Event) => {
      const t = e.target as Element;
      if (!box.current?.contains(t) && !t.closest(".stripe-bar, .dialog, .menu")) app.store.set({ tool: undefined });
    };
    document.addEventListener("pointerdown", outside, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      opener?.focus();
    };
  }, [narrow, tool]);
  if (!tool) return null;
  const auto = width === "medium" ? toolWidths.medium : tool === "changes" || tool === "review" ? toolWidths.review : tool === "sessions" ? toolWidths.sessions : toolWidths.other;
  const px = toolWidth ?? auto;
  return (
    <aside class={narrow ? "tool is-over" : "tool"} style={{ width: `${px}px` }} ref={box}>
      {tool === "files" && <FileTree />}
      {tool === "sessions" && <SessionsTool />}
      {tool === "needs" && <NeedsYou />}
      {tool === "changes" && <ChangesTool />}
      {tool === "review" && <ReviewTool />}
      {tool === "team" && <TeamTool />}
      {!narrow && (
        <Splitter
          inside
          axis="x"
          label="Tool window width"
          now={px}
          min={0}
          max={innerWidth}
          onDrag={(d) => app.setSizes({ toolWidth: (app.state.toolWidth ?? auto) + d })}
          onReset={() => app.setSizes({ toolWidth: undefined })}
        />
      )}
    </aside>
  );
}

function useTabTitle(tab: Tab): { title: string; waiting?: boolean; conflict?: boolean } {
  const app = useApp();
  switch (tab.kind) {
    case "file": {
      const b = app.buffers.get(fileKey(app.fileRef(tab)));
      const status = app.state.status;
      const conflict = typeof status === "object" && status.changes.some((c) => c.path === tab.path && c.conflict);
      return { title: baseOf(tab.path) + (b && isDirty(b) ? " •" : ""), conflict };
    }
    case "diff":
      return { title: baseOf(tab.path) + (tab.commit ? ` ${shortId(tab.commit)}` : " diff") };
    case "gitLog":
      return { title: gitLogTitle(tab) };
    case "commit":
      return { title: `Commit ${shortId(tab.commit)}` };
    case "compare":
      return { title: baseOf(tab.path) + " compare" };
    case "history":
      return { title: baseOf(tab.path) + " history" };
    case "folderHistory":
      return { title: (tab.path ? baseOf(tab.path) : "Project") + " history" };
    case "session": {
      const s = app.state.sessions?.find((x) => x.id === tab.sessionId);
      return { title: s?.name ?? "Session", waiting: s?.state === "waiting" };
    }
    case "sessionInfo":
      return { title: "Session info" };
    case "newSession":
      return { title: "New session" };
    case "projects":
      return { title: "Projects" };
    case "signin":
      return { title: "Sign in to Claude" };
    case "signinHelp":
      return { title: "Help" };
    case "trees":
      return { title: "Worktrees" };
    case "conflict":
      return { title: baseOf(tab.path) + " conflict", conflict: true };
    case "team":
      return { title: "Team" };
    case "review":
      return { title: reviewTitle(tab.checkout) };
    case "merge":
      return { title: "Confirm merge" };
    case "replace":
      return { title: "Replace in files" };
    case "settings":
      return { title: "Settings" };
    case "log":
      return { title: "Host log" };
  }
}

/**
 * A tab's context menu. strip is the tabs drawn beside it, which "Close
 * others" closes: in a merged group, the tabs of every group merged there.
 */
export function tabMenu(app: Controller, tab: Tab, strip: readonly Tab[]): MenuItem[] {
  const id = tabId(tab);
  const s = tab.kind === "session" ? app.state.sessions?.find((x) => x.id === tab.sessionId) : undefined;
  // Split from the group that holds the tab, which in a merged strip is not the one drawn.
  const holder = app.state.layout.groups.find((g) => g.tabs.some((x) => tabId(x) === id));
  return [
    { label: "Close", run: () => app.close(id) },
    { label: "Close others", run: () => strip.filter((x) => tabId(x) !== id).forEach((x) => app.close(tabId(x))), disabled: strip.length < 2 },
    {
      label: "Split right",
      run: () => app.split(id),
      disabled: app.state.layout.groups.length >= groupsAllowed(app.state.width) || !holder || holder.tabs.length < 2,
    },
    ...(tab.kind === "file" ? fileHistoryItems((t) => app.open(t), tab.checkout, tab.path, true) : []),
    ...(s ? sessionMenu(app, s) : []),
  ];
}

function GroupTab(p: { tab: Tab; group: number; index: number; selected: boolean; focused: boolean }) {
  const app = useApp();
  const menu = useMenu();
  const t = useTabTitle(p.tab);
  const id = tabId(p.tab);
  const wrap = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (p.selected) wrap.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [p.selected]);
  const open = (e: Event) => {
    const g = app.state.layout.groups[p.group];
    if (!g) return;
    menu.open(e, tabMenu(app, p.tab, g.tabs));
  };
  return (
    <div role="none" ref={wrap} class={t.conflict ? "tab-wrap is-conflict" : "tab-wrap"} onContextMenu={open}>
      <TabControl
        title={t.title}
        selected={p.selected}
        focusedGroup={p.focused}
        waiting={t.waiting}
        onSelect={() => app.focus(p.group, p.index)}
        onClose={() => app.close(id)}
      />
      {menu.node}
    </div>
  );
}

function TabBody({ tab }: { tab: Tab }) {
  switch (tab.kind) {
    case "file":
      return <FileTab tab={tab} />;
    case "diff":
      return <DiffTab key={tabId(tab)} tab={tab} />;
    case "compare":
      return <CompareTab tab={tab} />;
    case "gitLog":
      return <GitLogTab key={tabId(tab)} tab={tab} />;
    case "commit":
      return <CommitTab key={tabId(tab)} tab={tab} />;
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
    case "newSession":
      return <NewSession checkout={tab.checkout} />;
    case "projects":
      return <ProjectsTab />;
    case "signin":
      return <SignInTerminal />;
    case "signinHelp":
      return <SignInHelp />;
    case "trees":
      return <Trees />;
    case "team":
      return <TeamTab />;
    case "review":
      return <BranchDiff key={tabId(tab)} checkout={tab.checkout} />;
    case "merge":
      return <MergeTab key={tabId(tab)} checkout={tab.checkout} />;
    case "replace":
      return <ReplaceTab key={JSON.stringify(tab)} tab={tab} />;
    case "settings":
      return <SettingsTab />;
    case "log":
      return <LogTab />;
  }
}

function NoSessions() {
  const app = useApp();
  const { sessions = [], projectId } = useAppState();
  const none = !sessions.some((s) => s.projectId === projectId);
  const keys = useKeys();
  return (
    <div class="centre">
      <b>{none ? `No sessions in ${app.project?.name}` : "No tab is open"}</b>
      <span class="muted">Start Claude, resume an earlier conversation, or open a file.</span>
      <div class="actions">
        <Button
          variant="primary"
          disabledReason={app.whyReadOnly}
          onClick={() => app.open({ kind: "newSession" })}
        >
          New session
        </Button>
        <Button onClick={() => app.showTool("sessions", false)}>Resume</Button>
        <Button onClick={() => app.store.set({ command: { chip: "Files" } })}>Go to file {keys("commandBox")}</Button>
      </div>
    </div>
  );
}

export function EditorArea() {
  const app = useApp();
  const { layout, width } = useAppState();
  useStore(app.buffers.store); // dirty marks on tabs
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
    return tab ? <TabBody tab={tab} /> : <NoSessions />;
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
            style={{ flexGrow: shown.ratios[i] ?? 1 }}
            onFocusCapture={() => !isMerged(i) && app.focus(i)}
            onPointerDownCapture={() => !isMerged(i) && app.focus(i)}
          >
            {g.tabs.length > 0 && (
              <div class="tabs-row">
                <div class="tabs" role="tablist">
                  {g.tabs.map((tab, index) =>
                    isMerged(i) ? (
                      <div key={tabId(tab)} role="none" onClickCapture={() => select(tab)}>
                        <MergedTab tab={tab} selected={index === g.active} strip={g.tabs} />
                      </div>
                    ) : (
                      <GroupTab key={tabId(tab)} tab={tab} group={i} index={index} selected={index === g.active} focused={i === shown.focused} />
                    ),
                  )}
                </div>
                {isMerged(i) && mergedNote && (
                  <span
                    class="tabs-note"
                    title={`The window is too narrow to show ${layout.groups.length} editor groups side by side. Widen it to see them again.`}
                  >
                    {mergedNote}
                  </span>
                )}
              </div>
            )}
            <div class="group-body">{body(g)}</div>
          </section>
        </Fragment>
      ))}
    </main>
  );
}

/** A tab of the one group a narrow window draws. */
function MergedTab({ tab, selected, strip }: { tab: Tab; selected: boolean; strip: readonly Tab[] }) {
  const app = useApp();
  const menu = useMenu();
  const t = useTabTitle(tab);
  return (
    <div role="none" class={t.conflict ? "tab-wrap is-conflict" : "tab-wrap"} onContextMenu={(e) => menu.open(e, tabMenu(app, tab, strip))}>
      <TabControl title={t.title} selected={selected} focusedGroup waiting={t.waiting} onClose={() => app.close(tabId(tab))} />
      {menu.node}
    </div>
  );
}

/** The host is not on the relay. Everything on it still works. */
function Offline() {
  const app = useApp();
  const { relayDown } = useAppState();
  const [busy, setBusy] = useState(false);
  if (!relayDown) return null;
  if (relayDown === "refused") {
    return (
      <Banner tone="warning" title={`The relay refused ${app.machine}`}>
        <span class="grow">Other devices cannot connect. On that machine, open Settings, Remote and account, and turn remote access off and on.</span>
      </Banner>
    );
  }
  const retry = async () => {
    setBusy(true);
    await app.attempt(() => app.transport.call("remote.retry", {}));
    // The host says nothing about the attempt unless it works.
    setTimeout(() => setBusy(false), retryHold);
  };
  return (
    <Banner tone="warning" title={`${app.machine} cannot reach the relay`}>
      <span class="grow">Other devices cannot connect. Work on this machine is not affected. Retrying.</span>
      {!app.watchOnly && (
        <Button small busyLabel={busy ? "Retrying..." : undefined} onClick={() => void retry()}>
          Retry
        </Button>
      )}
    </Banner>
  );
}

function StatusBar() {
  const app = useApp();
  const { conn, sessions = [], status, cursor, width, projectId, relayDown, layout } = useAppState();
  const setup = setupStep(useContext(RemoteContext) !== undefined, layout);
  if (conn.status !== "connected") {
    const seen = conn.status === "disconnected" ? conn.lastSeen : undefined;
    return (
      <footer class="statusbar">
        <span class="is-bad">Disconnected</span>
        {seen && <span>last seen {seen.toLocaleTimeString()}</span>}
      </footer>
    );
  }
  const queue = projectId ? waiting(sessions) : [];
  const offscreen = queue.find((s) => !app.visibleSessions().includes(s.id));
  const overlaps = shared(sessions.filter((s) => s.projectId === projectId)).length;
  const working = sessions.filter((s) => s.state === "working").length;
  const conflicts = typeof status === "object" ? status.changes.filter((c) => c.conflict).length : 0;
  const small = isSmall(width);
  const wide = width === "wide" || width === "full";
  return (
    <footer class="statusbar">
      {relayDown && <span class="is-bad">{relayDown === "refused" ? "Relay refused" : "Relay offline"}</span>}
      {setup && <span>{setup}</span>}
      {offscreen && width !== "medium" && !small && (
        <button type="button" class="status-item is-offscreen ellipsis" onClick={() => app.openSession(offscreen.id)}>
          {offscreen.name} is waiting
        </button>
      )}
      {queue.length > 0 && (
        <button type="button" class="status-item is-waiting" onClick={() => app.showTool("needs", false)}>
          {plural(queue.length, "session")} waiting
        </button>
      )}
      {overlaps > 0 && !small && (
        <button type="button" class="status-item is-waiting" onClick={() => app.open({ kind: "trees" })}>
          {plural(overlaps, "overlap warning")}
        </button>
      )}
      {conflicts > 0 && (
        <button type="button" class="status-item is-bad" onClick={() => app.showTool("changes", false)}>
          {plural(conflicts, "merge conflict")}
        </button>
      )}
      {!small && working > 0 && <span>{working} working</span>}
      <span class="grow" />
      {app.watchOnly && <span>Watch only</span>}
      <LanguageStatus />
      <NotificationsButton />
      <DevicesButton />
      {wide && app.activeTab()?.kind === "file" && cursor && (
        <button type="button" class="status-item" onClick={() => app.store.set({ command: { chip: "Everything" } })}>
          Ln {cursor.line}, Col {cursor.col}
        </button>
      )}
      {wide && app.activeTab()?.kind === "file" && <span>UTF-8</span>}
      {!small && <span>{app.machine}</span>}
    </footer>
  );
}

export function Shell() {
  const app = useApp();
  const { conn, everConnected, projects, command, dockOpen, dockView, dockHeight, projectId, layout } = useAppState();
  useShortcuts();

  // A window that was connected stays, with its unsaved text, under a dialog.
  if (conn.status === "unauthorized" && !everConnected) {
    return (
      <div class="centre full">
        <h1>Open the address Flockdeck printed</h1>
        <p class="muted">This window has no valid key. Open the address printed in the terminal that started Flockdeck.</p>
      </div>
    );
  }
  if (conn.status === "outdated") {
    return (
      <div class="centre full">
        <h1>Update this page</h1>
        <Button variant="primary" onClick={() => location.reload()}>
          Reload
        </Button>
      </div>
    );
  }
  if (!everConnected) {
    return (
      <div class="centre full">
        <Loading text={conn.status === "disconnected" ? "Cannot reach this computer. Retrying..." : "Connecting..."} />
        {conn.status === "disconnected" && <Button onClick={() => app.transport.retryNow()}>Retry</Button>}
      </div>
    );
  }

  const none = projects?.length === 0;
  // These tabs are of the host, so they open before any project does.
  const front = activeTab(layout.groups[layout.focused]!)?.kind;
  const hostTab = front === "projects" || front === "settings" || front === "log";
  // Signing in comes before there is a project to open.
  const signingIn = layout.groups.some((g) => g.tabs.some((t) => t.kind === "signin" || t.kind === "signinHelp"));
  const handle = dockOpen && (
    <Splitter
      inside
      axis="y"
      label="Terminal height"
      now={dockHeight}
      min={minDock}
      max={innerHeight * maxDockShare}
      onDrag={(d) => app.setSizes({ dockHeight: Math.max(minDock, Math.min(app.state.dockHeight - d, innerHeight * maxDockShare)) })}
    />
  );
  return (
    <div class="shell">
      <Toolbar />
      <Sealed />
      <ViewOnly />
      <Offline />
      <Cutover />
      <div class="middle">
        <Stripe />
        <div class="work">
          <div class="work-top">
            {!none && <ToolWindow />}
            {!projects ? (
              <main class="groups">
                <Placeholder>Loading...</Placeholder>
              </main>
            ) : none && !hostTab && !signingIn ? (
              <main class="groups">
                <FirstOpen />
              </main>
            ) : (
              <EditorArea key={projectId} />
            )}
          </div>
          {dockOpen && (
            <div class="dock-wrap" style={{ height: `${dockHeight}px` }}>
              {dockView === "terminal" ? <Dock>{handle}</Dock> : <ResultsDock>{handle}</ResultsDock>}
            </div>
          )}
        </div>
      </div>
      <StatusBar />
      {command && <CommandBox />}
      <SpawnAsk />
      <Dialogs />
      <Disconnected />
      <Toast />
    </div>
  );
}
