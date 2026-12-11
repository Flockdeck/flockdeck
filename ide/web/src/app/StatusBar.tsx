// The line along the bottom of the window: what needs attention, and where the cursor is.
import { useStore } from "./store.ts";
import { clashCount } from "../trees/forecast.ts";
import { useContext } from "preact/hooks";
import { useApp, useAppPick } from "./ctx.ts";
import { isSmall } from "./layout.ts";
import { plural } from "./text.ts";
import { setupStep } from "../claude/setup.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { DevicesButton } from "../devices/Devices.tsx";
import { LanguageStatus } from "../editor/lsp/Results.tsx";
import { NotificationsButton } from "../notify/Notifications.tsx";
import { waiting } from "../sessions/model.ts";
import { shared } from "../trees/model.ts";

export function StatusBar() {
  const app = useApp();
  const { conn, sessions = [], status, cursor, width, projectId, relayDown, layout } = useAppPick("conn", "sessions", "status", "cursor", "width", "projectId", "relayDown", "layout");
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
  const forecast = useStore(app.forecast.store);
  const clashes = forecast.projectId === projectId ? clashCount(forecast.list) : 0;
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
      {clashes > 0 && !small && (
        <button type="button" class="status-item" title="Working trees whose work git predicts will conflict when merged. Opens Worktrees." onClick={() => app.open({ kind: "trees" })}>
          {plural(clashes, "predicted conflict")}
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
