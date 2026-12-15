// The stripes of pane buttons, as JetBrains IDEs have them: a pane's button
// is on the side of the window where the pane is, at the top for a side's
// panes and at the foot for the bottom's. Each shows or hides its pane.
import type { ComponentChildren } from "preact";
import { useRef } from "preact/hooks";
import { StripeButton } from "../controls/index.ts";
import { useRoving } from "./roving.ts";
import { arrowFocus } from "./arrows.ts";
import type { IconName } from "../controls/Icon.tsx";
import { useApp, useAppPick } from "./ctx.ts";
import { useKeys } from "./keyLabels.ts";
import { toggleDockWithFocus } from "./dockfocus.ts";
import { useSelect } from "./store.ts";
import { waitingCount } from "../sessions/model.ts";
import { stripeSpot, type PaneId, type StripeGroup, type StripeSide } from "../dock/model.ts";
import { panesOf } from "../desk/panes.ts";

interface Entry {
  pane: PaneId;
  /** Where the button is while the pane is in the editor or floating. */
  group: StripeGroup;
  icon: IconName;
  name: string;
  shortcut?: string;
  badge?: number;
  active: boolean;
  run: () => void;
}

// The panes that work with no project open: Settings and the terminal.
const anyTime = new Set<PaneId>(["settings", "terminal"]);

export function Stripe({ side }: { side: StripeSide }) {
  const app = useApp();
  const picked = useAppPick("panes", "dockView", "layout");
  const { dockView } = picked;
  const panes = panesOf(picked);
  const on = (p: PaneId) => app.paneShown(p);
  // The count, not the sessions: most session events leave it as it was.
  const count = useSelect(app.store, (s) => waitingCount(s.sessions));
  const keys = useKeys();
  const front = app.activeTab()?.kind;
  // With no project, only what is the host's works: the rest says to open one.
  const hasProject = useSelect(app.store, (s) => (s.projects?.length ?? 1) > 0);
  const entries: Entry[] = [
    { pane: "files", group: "top", icon: "files", name: "Files", shortcut: keys("files"), active: on("files"), run: () => app.showTool("files") },
    { pane: "sessions", group: "top", icon: "sessions", name: "Sessions", shortcut: keys("sessions"), badge: count || undefined, active: on("sessions") || on("needs"), run: () => app.showTool("sessions") },
    { pane: "changes", group: "top", icon: "changes", name: "Changes", shortcut: keys("changes"), active: on("changes") || on("review"), run: () => app.showTool("changes") },
    { pane: "trees", group: "top", icon: "trees", name: "Worktrees", shortcut: keys("worktrees"), active: on("trees"), run: () => app.open({ kind: "trees" }) },
    { pane: "team", group: "top", icon: "team", name: "Team", shortcut: keys("team"), active: front === "team" || on("team"), run: () => app.showTeam() },
    { pane: "structure", group: "top", icon: "structure", name: "Structure", shortcut: keys("structure"), active: on("structure"), run: () => app.showTool("structure") },
    { pane: "settings", group: "bottom", icon: "settings", name: "Settings", active: on("settings"), run: () => app.openSettings() },
    { pane: "results", group: "bottom", icon: "problems", name: "Problems", shortcut: keys("problems"), active: on("results") && dockView === "problems", run: () => app.toggleDockView("problems") },
    { pane: "results", group: "bottom", icon: "todo", name: "TODO", active: on("results") && dockView === "todo", run: () => app.toggleDockView("todo") },
    { pane: "results", group: "bottom", icon: "bookmarks", name: "Bookmarks", active: on("results") && dockView === "bookmarks", run: () => app.toggleDockView("bookmarks") },
    ...(app.watchOnly
      ? []
      : ([
          { pane: "tests", group: "bottom", icon: "tests", name: "Tests", active: on("tests"), run: () => app.toggleDockView("tests") },
          { pane: "debug", group: "bottom", icon: "debug", name: "Debug", active: on("debug"), run: () => app.toggleDockView("debug") },
        ] satisfies Entry[])),
    { pane: "search", group: "bottom", icon: "search", name: "Search", active: on("search"), run: () => app.togglePane("search") },
    { pane: "terminal", group: "bottom", icon: "terminal", name: "Terminal", shortcut: keys("dock"), active: on("terminal"), run: () => void toggleDockWithFocus(app) },
  ];
  const here = entries.map((e) => ({ e, spot: stripeSpot(panes.place[e.pane], e.group) })).filter((x) => x.spot.side === side);
  if (side === "right" && here.length === 0) return null;
  const buttons = (group: StripeGroup): ComponentChildren =>
    here
      .filter((x) => x.spot.group === group)
      .map(({ e }) => (
        <StripeButton key={e.name} icon={e.icon} name={e.name} shortcut={e.shortcut} badge={e.badge} active={e.active} disabledReason={!hasProject && !anyTime.has(e.pane) ? "Open a project first" : undefined} onClick={e.run} />
      ));
  return (
    <StripeBar side={side}>
      {buttons("top")}
      <span class="grow" />
      {buttons("bottom")}
    </StripeBar>
  );
}

/**
 * The bar of tool window buttons, as one Tab stop: Up and Down move between
 * its buttons, round from the last to the first, and Home and End go to the ends.
 */
function StripeBar(p: { side: StripeSide; children: ComponentChildren }) {
  const bar = useRef<HTMLElement>(null);
  useRoving(bar, ".stripe");
  return (
    <nav
      ref={bar}
      class={"stripe-bar stripe-" + p.side}
      aria-label={p.side === "left" ? "Tool windows" : "Tool windows on the right"}
      onKeyDown={(e) => {
        const all = [...e.currentTarget.querySelectorAll<HTMLElement>(".stripe:not(:disabled)")];
        if (e.key === "Home" || e.key === "End") {
          e.preventDefault();
          return (e.key === "Home" ? all[0] : all.at(-1))?.focus();
        }
        if (arrowFocus(e.key, all, e.target, true)) e.preventDefault();
      }}
    >
      {p.children}
    </nav>
  );
}
