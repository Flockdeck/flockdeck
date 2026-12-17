// The window: toolbar, stripe, the dock areas around the editor groups, the
// floating panes and status bar.
import type { RenderableProps } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { Announce, Button, Chip, Logo } from "../controls/index.ts";
import { escapesToEditor, focusEditor } from "./dockfocus.ts";
import { perform } from "./perform.ts";
import { useDesktopApp } from "./desktopBridge.ts";
import { Loading, useMenu, type MenuItem } from "./bits.tsx";
import { isMac, useApp, useAppPick, useWindow } from "./ctx.ts";
import { useKeys } from "./keyLabels.ts";
import { activeTab } from "./layout.ts";
import { Disconnected } from "./Disconnected.tsx";
import { LateDialogs, Notice } from "./lateOverlays.tsx";
import { Announcer } from "./announce.tsx";
import { Desk } from "../desk/desk.ts";
import { TestsSaid } from "../testing/said.tsx";
import { WhatsNewNotice } from "../whatsnew/Notice.tsx";
import { actionFor, doubleShift, focusOf } from "./shortcuts.ts";
import { changedOn } from "../settings/keys.ts";
import { EditorArea } from "./EditorArea.tsx";
import { StatusBar } from "./StatusBar.tsx";
import { Stripe } from "./ToolWindow.tsx";
import { DebugKeys } from "../debug/keys.tsx";
import { DockArea, DropTargets, Floats, PaneLayer } from "../dock/Panes.tsx";
import { inDesktopWindow } from "../devices/model.ts";
import { Offline } from "../devices/Offline.tsx";
import { DiskFull } from "./DiskFull.tsx";
import { StateNotices } from "./StateNotices.tsx";
import { RemoteContext, Sealed, ViewOnly } from "../devices/Remote.tsx";
import { RemoteChip } from "../devices/RemoteChip.tsx";
import { checkoutName } from "../sessions/model.ts";
import { SpawnAsk } from "../team/SpawnQuestion.tsx";
import { UsageButton } from "../usage/Usage.tsx";
import { plural, projectLabel, visible } from "./text.ts";
import { useSelect, useStore } from "./store.ts";
import { lazy } from "./lazy.tsx";
import type { Controller } from "./controller.ts";
import { usePushTap } from "../phone/app/pushTap.ts";
import type { TapTarget } from "../phone/app/tapTarget.ts";

// Shown only on demand, or before any project is open, so loaded then.
const CommandBox = lazy(() => import("../search/CommandBox.tsx").then((m) => m.CommandBox));
const FirstOpen = lazy(() => import("../projects/ProjectsTab.tsx").then((m) => m.FirstOpen));

function useShortcuts() {
  const app = useApp();
  useWindow(app);
  useEffect(() => {
    const twice = doubleShift();
    const mac = isMac();
    const desktopWindow = inDesktopWindow();
    const onKey = (e: KeyboardEvent) => {
      if (app.state.recording) return;
      if (twice.press(e, e.timeStamp)) {
        app.store.set({ command: { chip: "Everything" } });
        return;
      }
      const target = e.target as HTMLElement;
      const action = actionFor(e, focusOf(target), mac, changedOn(app.state.settings, mac), desktopWindow);
      if (!action) return;
      // Overlays and fields handle their own Esc.
      if (action.type === "escape") {
        if (escapesToEditor(target)) focusEditor();
        if (app.state.width === "narrow") (app.hideArea("left"), app.hideArea("right"));
        return;
      }
      // A modal dialog owns the keyboard.
      if (app.state.dialog || app.state.conn.status !== "connected") return void e.preventDefault();
      e.preventDefault();
      e.stopPropagation();
      perform(app, action);
    };
    const onPointer = () => twice.click();
    const onFocus = () => app.statusNow();
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("pointerdown", onPointer, true);
    window.addEventListener("focus", onFocus);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("pointerdown", onPointer, true);
      window.removeEventListener("focus", onFocus);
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
  // Which chip's menu is open, for its aria-expanded.
  const [picked, setPicked] = useState<"project" | "branch">();
  const project = app.project;
  const keys = useKeys();
  const projectMenu = (): MenuItem[] => [
    ...projects.map((p) => {
      const n = (app.state.sessions ?? []).filter((s) => s.projectId === p.id && s.state !== "exited").length;
      const hint = p.id === projectId ? "current" : n ? plural(n, "session") : undefined;
      return { label: projectLabel(p, projects), hint, run: () => app.switchProject(p.id) };
    }),
    { label: "Projects", run: () => app.open({ kind: "projects" }), separated: true },
    { label: "Team and roles", run: () => app.open({ kind: "team" }) },
    { label: "Claude and API keys", run: () => app.openSettings("claude") },
  ];
  const branchMenu = () =>
    branch !== undefined
      ? [
          { label: `${app.project?.name} (project folder)`, run: () => app.setCheckout("") },
          { label: "Worktrees", run: () => app.open({ kind: "trees" }) },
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
        <span class="toolbar-pick" onClickCapture={(e) => (setPicked("project"), menu.open(e, projectMenu()))}>
          <Chip title={project.name} label={`Project ${project.name}`} menu expanded={menu.isOpen && picked === "project"}>
            <b class="ellipsis">{project.name}</b> ▾
          </Chip>
        </span>
      )}
      {!project && <Chip>No project</Chip>}
      {branch !== undefined && (
        <span class="toolbar-pick" onClickCapture={(e) => (setPicked("branch"), menu.open(e, branchMenu()))}>
          <Chip title={visible(branch)} label={`Branch ${visible(branch)}`} menu expanded={menu.isOpen && picked === "branch"}>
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

/** What a tap on a push notification opens here, as the phone opens it. With nothing to open, the window stays as it was. */
function openTapped(app: Controller, t: TapTarget | undefined): void {
  if (t?.kind === "session") app.showSession(t.sessionId);
  else if (t?.kind === "branch") app.reviewSession(t.sessionId);
  else if (t?.kind === "team") app.open({ kind: "team" });
  else if (t?.kind === "devices") app.openSettings("devices");
}

/**
 * The desktop window. Its models (src/desk) come with its code and are
 * attached as it first draws. fromPush: the page was opened by a tap on a
 * notification, as on a laptop paired as a device.
 */
export function Shell(p: RenderableProps<{ fromPush?: boolean }>) {
  const app = useApp();
  useState(() => app.attachDesk((host) => new Desk(host)));
  usePushTap(!!p.fromPush, useContext(RemoteContext)?.machineId, (t) => openTapped(app, t));
  return <DeskWindow />;
}

function DeskWindow() {
  const app = useApp();
  const { conn, everConnected, projects, command, projectId, layout } = useAppPick("conn", "everConnected", "projects", "command", "projectId", "layout");
  useShortcuts();
  useDesktopApp();
  // Once a first connection fails, the page says so until one works: each retry
  // passes through connecting, which would put back "Connecting..." and say it all again.
  const failed = useRef(false);
  if (conn.status === "disconnected") failed.current = true;
  else if (conn.status === "connected") failed.current = false;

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
        <Loading text={failed.current ? `Cannot reach Flockdeck on ${app.machine}. If it was stopped, start it again. Still trying.` : "Connecting..."} waits={false} />
        {failed.current && (
          <Button busyLabel={conn.status === "connecting" ? "Trying..." : undefined} onClick={() => app.transport.retryNow()}>
            Try again
          </Button>
        )}
      </div>
    );
  }

  const none = projects?.length === 0;
  // These tabs are of the host, so they open before any project does.
  const front = activeTab(layout.groups[layout.focused]!)?.kind;
  const hostTab = front === "projects" || front === "settings" || front === "log";
  // Signing in comes before there is a project to open.
  const signingIn = layout.groups.some((g) => g.tabs.some((t) => t.kind === "signin" || t.kind === "signinHelp"));
  return (
    <div class="shell">
      <Toolbar />
      <Sealed />
      <ViewOnly />
      <Offline />
      <DiskFull />
      <StateNotices />
      <div class="middle">
        <Stripe side="left" />
        <div class="work">
          <div class="work-top">
            {!none && <DockArea area="left" />}
            {!projects ? (
              <main class="groups">
                <Loading text="Loading..." />
              </main>
            ) : none && !hostTab && !signingIn ? (
              <main class="groups">
                <FirstOpen />
              </main>
            ) : (
              <EditorArea key={projectId} />
            )}
            {!none && <DockArea area="right" />}
          </div>
          <DockArea area="bottom" />
        </div>
        <Stripe side="right" />
      </div>
      <Floats />
      <PaneLayer />
      <DropTargets />
      <StatusBar />
      <NavSaid />
      {command && <CommandBox />}
      <SpawnAsk />
      <LateDialogs />
      <Disconnected />
      <Notice />
      <Announcer />
      <TestsSaid />
      <WhatsNewNotice />
      <DebugKeys />
    </div>
  );
}

/** What a bookmark key did, for a screen reader. It stays on the page so that each new text is read. */
function NavSaid() {
  const app = useApp();
  return <Announce text={useStore(app.desk.nav.store).said} />;
}
