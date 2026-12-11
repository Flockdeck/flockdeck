// The window: toolbar, stripe, tool window, editor groups, dock and status bar.
import { useEffect } from "preact/hooks";
import { Announce, Button, Chip, Logo, Placeholder } from "../controls/index.ts";
import { toggleDockWithFocus, toolShortcut, worktreesShortcut } from "./dockfocus.ts";
import { Loading, Splitter, useMenu, type MenuItem } from "./bits.tsx";
import { isMac, useApp, useAppPick, useWindow, useKeys } from "./ctx.ts";
import { activeTab } from "./layout.ts";
import { Dialogs, Disconnected, Toast } from "./Overlays.tsx";
import { actionFor, doubleShift, type Focus } from "./shortcuts.ts";
import { changedOn } from "../settings/model.ts";
import { EditorArea } from "./EditorArea.tsx";
import { StatusBar } from "./StatusBar.tsx";
import { Stripe, ToolWindow } from "./ToolWindow.tsx";
import { fileKey } from "../files/buffers.ts";
import { ResultsDock } from "../editor/lsp/Results.tsx";
import { DebugDock, DebugKeys } from "../debug/DebugDock.tsx";
import { TestsDock } from "../testing/TestsDock.tsx";
import { FirstOpen } from "../projects/ProjectsTab.tsx";
import { CommandBox } from "../search/CommandBox.tsx";
import { findQuery } from "../search/search.ts";
import { Offline } from "../devices/Offline.tsx";
import { RemoteChip, Sealed, ViewOnly } from "../devices/Remote.tsx";
import { checkoutName } from "../sessions/model.ts";
import { SpawnAsk } from "../team/SpawnAsk.tsx";
import { UsageButton } from "../usage/Usage.tsx";
import { Dock } from "../term/TerminalView.tsx";
import { plural, visible } from "./text.ts";
import { useSelect, useStore } from "./store.ts";

// The smallest the dock can be dragged to, in px, and the largest share of the window's height.
const minDock = 96;
const maxDockShare = 0.6;

function useShortcuts() {
  const app = useApp();
  useWindow(app);
  useEffect(() => {
    const twice = doubleShift();
    const mac = isMac();
    const onKey = (e: KeyboardEvent) => {
      if (app.state.recording) return;
      if (twice.press(e, e.timeStamp)) {
        app.store.set({ command: { chip: "Everything" } });
        return;
      }
      const target = e.target as HTMLElement;
      const focus: Focus = target.closest?.(".term") ? "terminal" : target.closest?.("[data-editor]") ? "editor" : "other";
      const action = actionFor(e, focus, mac, changedOn(app.state.settings, mac));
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
      if (action.type === "commandBox") {
        const query = action.chip === "Text in files" ? findQuery(window.getSelection()?.toString() ?? "") : undefined;
        app.store.set({ command: { chip: action.chip, query } });
      }
      else if (action.type === "dock") void toggleDockWithFocus(app);
      else if (action.type === "problems") app.toggleDockView("problems");
      else if (action.type === "waiting") app.nextWaiting(action.step);
      else if (action.type === "help") app.store.set({ dialog: { kind: "help" } });
      else if (action.type === "settings") app.openSettings();
      else if (action.type === "rerun") void app.runs.rerun();
      else if (action.type === "runToCursor") void app.debug.runToCursor();
      else if (action.type === "evaluate") app.debug.askEvaluate(window.getSelection()?.toString() ?? "");
      else if (action.type === "go") app.nav.go(action.step);
      else if (action.type === "toggleBookmark") app.nav.toggleBookmark();
      else if (action.type === "mnemonicBookmark") app.askBookmarkMnemonic();
      else if (action.type === "replace") {
        if (!app.readOnly) app.open({ kind: "replace" });
      }
      else if (action.type === "save") {
        const tab = app.activeTab();
        // A conflict is saved by its own buttons, which also mark it resolved.
        if (tab?.kind === "file" || tab?.kind === "compareFiles") void app.save(fileKey(app.fileRef(tab)));
      } else if (action.tool === "worktrees") worktreesShortcut(app);
      else toolShortcut(app, action.tool);
    };
    const onPointer = () => twice.click();
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("pointerdown", onPointer, true);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("pointerdown", onPointer, true);
    };
  }, []);
}

function Toolbar() {
  const app = useApp();
  // Not the sessions or the whole status, which change with every event: the
  // menus read the sessions when they open.
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  const branch = useSelect(app.store, (s) => (typeof s.status === "object" ? s.status.checkout.branch : undefined));
  const menu = useMenu();
  const project = app.project;
  const keys = useKeys();
  const projectMenu = (): MenuItem[] => [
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
    branch !== undefined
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
        <span class="toolbar-pick" onClickCapture={(e) => menu.open(e, projectMenu())}>
          <Chip title={project.name}>
            <b class="ellipsis">{project.name}</b> ▾
          </Chip>
        </span>
      )}
      {!project && <Chip>No project</Chip>}
      {branch !== undefined && (
        <span class="toolbar-pick" onClickCapture={(e) => menu.open(e, branchMenu())}>
          <Chip title={visible(branch)}>
            <span class="ellipsis">{visible(branch)}</span> ▾
          </Chip>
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
      {project && !app.watchOnly && (
        <Chip disabledReason={app.whyReadOnly} onClick={() => app.open({ kind: "newSession" })}>
          + New session
        </Chip>
      )}
      {menu.node}
    </header>
  );
}

export function Shell() {
  const app = useApp();
  const { conn, everConnected, projects, command, dockOpen, dockView, dockHeight, projectId, layout } = useAppPick(
    "conn", "everConnected", "projects", "command", "dockOpen", "dockView", "dockHeight", "projectId", "layout",
  );
  useShortcuts();

  // A window that was connected stays, with its unsaved text, under a dialog.
  if (conn.status === "unauthorized" && !everConnected) {
    return (
      <div class="centre full">
        <h1>Open the address Flockdeck printed</h1>
        <p class="muted">This page has no valid access token. Open the address printed in the terminal that started Flockdeck, or run flockdeck with no command to open it.</p>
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
        <Loading text={conn.status === "disconnected" ? `Cannot reach Flockdeck on ${app.machine}. If it was stopped, start it again. Retrying...` : "Connecting..."} />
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
              {dockView === "terminal" ? <Dock>{handle}</Dock> : dockView === "debug" ? <DebugDock>{handle}</DebugDock> : dockView === "tests" ? <TestsDock>{handle}</TestsDock> : <ResultsDock>{handle}</ResultsDock>}
            </div>
          )}
        </div>
      </div>
      <StatusBar />
      <NavSaid />
      {command && <CommandBox />}
      <SpawnAsk />
      <Dialogs />
      <Disconnected />
      <Toast />
      <DebugKeys />
    </div>
  );
}

/** What a bookmark key did, for a screen reader. It stays on the page so that each new text is read. */
function NavSaid() {
  const app = useApp();
  return <Announce text={useStore(app.nav.store).said} />;
}
