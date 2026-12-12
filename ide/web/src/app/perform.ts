// What a shortcut does, from a key press or the desktop app's menu.
import type { Controller } from "./controller.ts";
import { cycleRegion, toggleDockWithFocus, toolShortcut, worktreesShortcut } from "./dockfocus.ts";
import type { Action } from "./shortcuts.ts";
import { goToLine } from "../search/CommandBox.tsx";
import { findQuery } from "../search/search.ts";
import { fileKey } from "../files/buffers.ts";

/** Does what action says. Escape is the key handler's own, as it depends on where the key was pressed. */
export function perform(app: Controller, action: Exclude<Action, { type: "escape" }>): void {
  if (action.type === "commandBox") {
    const query = action.chip === "Text in files" ? findQuery(window.getSelection()?.toString() ?? "") : undefined;
    app.store.set({ command: { chip: action.chip, query } });
  }
  else if (action.type === "dock") void toggleDockWithFocus(app);
  else if (action.type === "problems") app.toggleDockView("problems");
  else if (action.type === "waiting") app.nextWaiting(action.step);
  else if (action.type === "session") app.nextSession(action.step);
  else if (action.type === "help") app.store.set({ dialog: { kind: "help" } });
  else if (action.type === "region") cycleRegion(action.step);
  else if (action.type === "selectInFiles") {
    const tab = app.activeTab();
    if (tab?.kind === "file") app.selectInFiles(tab);
  }
  else if (action.type === "goToLine") {
    if (app.activeTab()?.kind === "file") goToLine(app);
  }
  else if (action.type === "settings") app.openSettings();
  else if (action.type === "splitRight") app.splitFocused();
  else if (action.type === "rerun") void app.desk.runs.rerun();
  else if (action.type === "runToCursor") void app.desk.debug.runToCursor();
  else if (action.type === "evaluate") app.desk.debug.askEvaluate(window.getSelection()?.toString() ?? "");
  else if (action.type === "go") app.desk.nav.go(action.step);
  else if (action.type === "toggleBookmark") app.desk.nav.toggleBookmark();
  else if (action.type === "mnemonicBookmark") app.desk.askBookmarkMnemonic();
  else if (action.type === "replace") {
    if (!app.readOnly) app.open({ kind: "replace" });
  }
  else if (action.type === "save") {
    const tab = app.activeTab();
    // A conflict is saved by its own buttons, which also mark it resolved.
    if (tab?.kind === "file" || tab?.kind === "compareFiles") void app.save(fileKey(app.fileRef(tab)));
  } else if (action.tool === "worktrees") worktreesShortcut(app);
  else toolShortcut(app, action.tool);
}
