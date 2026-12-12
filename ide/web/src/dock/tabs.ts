// A pane in the editor is a tab. Settings, Worktrees, Run configurations and
// Replace in files were tabs before they could move, and keep their own
// kinds of tab.
import type { Tab } from "../app/layout.ts";
import type { PaneId } from "./model.ts";

const ownTab = (p: PaneId): p is "settings" | "trees" | "runs" | "replace" => p === "settings" || p === "trees" || p === "runs" || p === "replace";

/** The tab a pane is in the editor. */
export const paneTab = (p: PaneId): Tab => (ownTab(p) ? { kind: p } : { kind: "pane", pane: p });

/** The pane a tab shows, if it is one. */
export const paneOfTab = (t: Tab): PaneId | undefined => (t.kind === "pane" ? t.pane : ownTab(t.kind as PaneId) ? (t.kind as PaneId) : undefined);
