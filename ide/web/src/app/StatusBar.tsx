// The line along the bottom of the window: what needs attention, and where the cursor is.
import { useSelect } from "./store.ts";
import { clashCount } from "../trees/forecast.ts";
import { useContext, useState } from "preact/hooks";
import { useApp, useAppPick } from "./ctx.ts";
import { isSmall } from "./layout.ts";
import { plural } from "./text.ts";
import { Announce } from "../controls/index.ts";
import { setupStep } from "../claude/setup.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { DevicesButton } from "../devices/DevicesButton.tsx";
import { LanguageStatus } from "../editor/lsp/LanguageStatus.tsx";
import { NotificationsDialog } from "./views.ts";
import { waiting } from "../sessions/model.ts";
import { shared } from "../trees/shared.ts";
import { leftTrees } from "../trees/running.ts";
import { goToLine } from "../search/open.ts";
import type { Selected } from "./controller.ts";

export function StatusBar() {
  const app = useApp();
  const { conn, width, projectId, relayDown, layout, fullIde } = useAppPick("conn", "width", "projectId", "relayDown", "layout", "fullIde");
  const setup = setupStep(useContext(RemoteContext) !== undefined, layout);
  // Counts, not the sessions or the status: most of their events change none.
  const { queue, offscreenId, offscreenName, overlaps, working, conflicts } = useSelect(app.store, (st) => {
    const sessions = st.sessions ?? [];
    const queued = st.projectId ? waiting(sessions) : [];
    const shown = app.visibleSessions();
    const offscreen = queued.find((x) => !shown.includes(x.id));
    return {
      queue: queued.length,
      offscreenId: offscreen?.id,
      offscreenName: offscreen?.name,
      overlaps: shared(sessions.filter((x) => x.projectId === st.projectId)).length,
      working: sessions.filter((x) => x.state === "working").length,
      conflicts: typeof st.status === "object" ? st.status.changes.filter((c) => c.conflict).length : 0,
    };
  });
  const clashes = useSelect(app.forecast.store, (f) => (f.projectId === projectId ? clashCount(f.list) : 0));
  // The worktrees no session runs in, drawn again only when that count changes.
  const trees = useSelect(app.forecast.store, (f) => (f.projectId === projectId ? f.list : undefined));
  const left = useSelect(app.store, (st) => (trees && st.projectId ? leftTrees(trees, st.sessions ?? [], st.projectId).length : 0));
  // The way back from Open the full IDE on a phone.
  const phoneLayout = width === "phone" && fullIde && (
    <button type="button" class="status-item" onClick={() => app.store.set({ fullIde: false })}>
      Phone layout
    </button>
  );
  if (conn.status !== "connected") {
    const seen = conn.status === "disconnected" ? conn.lastSeen : undefined;
    return (
      <footer class="statusbar">
        {phoneLayout}
        <span class="is-bad">Disconnected</span>
        {seen && <span>last seen {seen.toLocaleTimeString()}</span>}
      </footer>
    );
  }
  const small = isSmall(width);
  const wide = width === "wide" || width === "full";
  return (
    <footer class="statusbar">
      {/* Read out as the count changes, whether or not notices are on. */}
      <Announce text={queue > 0 ? `${plural(queue, "session")} waiting` : ""} />
      {phoneLayout}
      {relayDown && <span class="is-bad">{relayDown === "refused" ? "Relay refused" : "Relay offline"}</span>}
      {setup && <span>{setup}</span>}
      {offscreenId && width !== "medium" && !small && (
        <button type="button" class="status-item is-offscreen ellipsis" onClick={() => app.openSession(offscreenId)}>
          {offscreenName} is waiting
        </button>
      )}
      {queue > 0 && (
        <button type="button" class="status-item is-waiting" onClick={() => app.showTool("needs", false)}>
          {plural(queue, "session")} waiting
        </button>
      )}
      {overlaps > 0 && !small && (
        <button type="button" class="status-item is-waiting" onClick={() => app.open({ kind: "trees" })}>
          {plural(overlaps, "overlap warning")}
        </button>
      )}
      {clashes > 0 && !small && (
        <button type="button" class="status-item" title="Working trees whose work git predicts will conflict when merged. Opens Worktrees." onClick={() => app.open({ kind: "trees" })}>
          {plural(clashes, "predicted conflict")}
        </button>
      )}
      {left > 0 && !small && !app.watchOnly && (
        <button type="button" class="status-item" title="Worktrees Flockdeck made that no session runs in: merge, remove or discard each. Opens Worktrees." onClick={() => app.open({ kind: "trees" })}>
          {left === 1 ? "1 worktree with no session" : `${left} worktrees with no session`}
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
      {!small && app.activeTab()?.kind === "file" && <Caret />}
      {wide && app.activeTab()?.kind === "file" && <span>UTF-8</span>}
      {!small && <span>{app.machine}</span>}
    </footer>
  );
}

/** "3 carets, 12 chars" or "12 chars, 2 lines": the size of a selection, for the status bar. */
export function selectedText(s: Selected): string {
  const parts = [
    ...(s.carets > 1 ? [plural(s.carets, "caret")] : []),
    ...(s.chars > 0 ? [plural(s.chars, "char")] : []),
    ...(s.carets === 1 && s.lines > 1 ? [plural(s.lines, "line")] : []),
  ];
  return parts.join(", ");
}

/** Where the caret is: apart, so that a caret move draws only this. */
function Caret() {
  const app = useApp();
  const { cursor } = useAppPick("cursor");
  if (!cursor) return null;
  return (
    <button type="button" class="status-item" title="Go to line" onClick={() => goToLine(app)}>
      Ln {cursor.line}, Col {cursor.col}
      {cursor.selected && ` (${selectedText(cursor.selected)})`}
    </button>
  );
}

/** The status bar's Notifications, whose dialog loads its code when it opens. */
function NotificationsButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" class="status-item" onClick={() => setOpen(true)}>
        Notifications
      </button>
      {open && <NotificationsDialog onClose={() => setOpen(false)} />}
    </>
  );
}
