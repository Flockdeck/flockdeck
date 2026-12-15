// The tabs of an editor group, their titles and their context menu.
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Tab as TabControl } from "../controls/index.ts";
import { useMenu, type MenuItem } from "./bits.tsx";
import { fileItems } from "../files/fileMenu.ts";
import type { Controller } from "./controller.ts";
import { isMac, useApp, useAppPick } from "./ctx.ts";
import { bindingOf, changedOn, comboLabel } from "../settings/model.ts";
import { externalName, groupsAllowed, tabId, type Tab } from "./layout.ts";
import { isPinned, moveToGroup, tabsToClose } from "./tabMoves.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { baseOf, dirOf } from "../files/paths.ts";
import { sessionMenu } from "../sessions/actions.ts";
import { mayBeStuck } from "../sessions/order.ts";
import { reviewTitle } from "../review/title.ts";
import { gitLogTitle, linesLabel, shortId } from "../gitlog/model.ts";
import { refLabel } from "../compare/model.ts";
import { askRenameFile } from "../files/move.ts";
import { visible } from "./text.ts";
import { paneNames } from "../dock/model.ts";

function useTabTitle(tab: Tab): TabTitle {
  const app = useApp();
  // A file's conflict mark follows the statuses read.
  useAppPick("status", "repoStatus", "repos");
  return tabTitle(app, tab);
}

/** mark is a session's state when it is news: waiting, may be stuck, or exited. */
type TabTitle = { title: string; waiting?: boolean; mark?: string; conflict?: boolean; unsaved?: boolean };

/** A tab's title, and the marks beside it. */
export function tabTitle(app: Controller, tab: Tab): TabTitle {
  switch (tab.kind) {
    case "file": {
      const b = app.buffers.get(fileKey(app.fileRef(tab)));
      return { title: visible(baseOf(tab.path)), unsaved: !!b && isDirty(b), conflict: app.conflicted(tab.checkout, tab.path) };
    }
    case "diff":
      return { title: visible(baseOf(tab.path)) + (tab.commit ? ` ${shortId(tab.commit)}` : " diff") };
    case "gitLog":
      return { title: gitLogTitle(tab) };
    case "commit":
      return { title: `Commit ${shortId(tab.commit)}` };
    case "stashes":
      return { title: "Stashes" };
    case "compare":
      return { title: visible(baseOf(tab.path)) + " compare" };
    case "compareRef":
      return { title: `${visible(baseOf(tab.path))} vs ${tab.ref ? refLabel(tab.ref) : "branch"}` };
    case "fileAt":
      return { title: `${visible(baseOf(tab.path))} at ${shortId(tab.ref)}` };
    case "external":
      return { title: visible(externalName(tab.path)) };
    case "compareTree":
      return { title: `Uncommitted changes vs ${tab.ref ? refLabel(tab.ref) : "branch"}` };
    case "compareCommits":
      return { title: `${refLabel(tab.from)} to ${refLabel(tab.ref)}` };
    case "compareBranches":
      return { title: tab.a && tab.b ? `${refLabel(tab.a)} vs ${refLabel(tab.b)}` : "Compare branches" };
    case "compareFiles": {
      const b = app.buffers.get(fileKey(app.fileRef(tab)));
      return { title: `${visible(baseOf(tab.path))} vs ${tab.with ? visible(baseOf(tab.with)) : "clipboard"}`, unsaved: !!b && isDirty(b) };
    }
    case "compareFolders":
      return { title: `${visible(baseOf(tab.path)) || "Project"} vs ${visible(baseOf(tab.with)) || "project"}` };
    case "lineHistory":
      return { title: `${visible(baseOf(tab.path))} ${linesLabel(tab.start, tab.end)} history` };
    case "history":
      return { title: visible(baseOf(tab.path)) + " history" };
    case "folderHistory":
      return { title: (tab.path ? visible(baseOf(tab.path)) : "Project") + " history" };
    case "session": {
      const s = app.state.sessions?.find((x) => x.id === tab.sessionId);
      // Waiting, and maybe stuck, want you: the tab's edge says so. An exited session is only said.
      const mark = !s ? undefined : s.state === "waiting" ? "waiting" : mayBeStuck(s) ? "may be stuck" : s.state === "exited" ? "exited" : undefined;
      return { title: s?.name ?? "Session", waiting: mark === "waiting" || mark === "may be stuck", mark };
    }
    case "sessionInfo":
      return { title: "Session info" };
    case "branchSummary":
      return { title: "On its branch" };
    case "conversation":
      return { title: tab.title ? visible(tab.title) : "Conversation" };
    case "newSession":
      return { title: "New session" };
    case "projects":
      return { title: "Projects" };
    case "signin":
      return { title: "Sign in to Claude" };
    case "signinHelp":
      return { title: "Help" };
    case "whatsNew":
      return { title: "What's new" };
    case "trees":
      return { title: "Worktrees" };
    case "conflict":
      return { title: visible(baseOf(tab.path)) + " conflict", conflict: true };
    case "team":
      return { title: "Team" };
    case "runs":
      return { title: "Run configurations" };
    case "review":
      return { title: reviewTitle(tab.checkout) };
    case "merge":
      return { title: "Confirm merge" };
    case "replace":
      return { title: "Replace in files" };
    case "settings":
      return { title: "Settings" };
    case "log":
      return { title: "Flockdeck log" };
    case "pane":
      return { title: paneNames[tab.pane] };
  }
}

/**
 * A file tab's folder, when another file of the same name is open beside it,
 * and its path to show on hover.
 */
export function fileTabNames(tab: Tab, strip: readonly Tab[]): { hint?: string; tooltip?: string } {
  if (tab.kind !== "file") return {};
  const name = visible(baseOf(tab.path));
  const twin = strip.some((t) => t.kind === "file" && t.path !== tab.path && visible(baseOf(t.path)) === name);
  return { hint: twin ? visible(dirOf(tab.path)) || "top folder" : undefined, tooltip: visible(tab.path) };
}

/**
 * A tab's context menu. strip is the tabs drawn beside it, which "Close
 * others" closes: in a merged group, the tabs of every group merged there.
 */
export function tabMenu(app: Controller, tab: Tab, strip: readonly Tab[]): MenuItem[] {
  const s = tab.kind === "session" ? app.state.sessions?.find((x) => x.id === tab.sessionId) : undefined;
  return [
    ...tabLayoutItems(app, tab, strip),
    ...(tab.kind === "file"
      ? [
          ...fileItems(app, tab.checkout, tab.path),
          { label: "Rename file...", separated: true, disabled: app.readOnly || !app.state.projectId, run: () => askRenameFile(app, { projectId: app.state.projectId!, checkout: tab.checkout }, tab.path) },
        ]
      : []),
    ...(s ? sessionMenu(app, s) : []),
  ];
}

/** Reopen closed tab, naming the tab it brings back. */
export function reopenItem(app: Controller): MenuItem {
  const last = app.closedTabs()[0];
  return { label: "Reopen closed tab", hint: last && tabTitle(app, last).title, disabled: !last, run: () => app.reopenClosed() };
}

/** Closing, pinning and splitting a tab, in its menu and in Search. */
export function tabLayoutItems(app: Controller, tab: Tab, strip: readonly Tab[]): MenuItem[] {
  const id = tabId(tab);
  // Split from the group that holds the tab, which in a merged strip is not the one drawn.
  const holder = app.state.layout.groups.find((g) => g.tabs.some((x) => tabId(x) === id));
  const layout = app.state.layout;
  const closing = (which: Parameters<typeof tabsToClose>[3]) => tabsToClose(layout, strip, id, which, (t) => app.unsaved(t));
  const closeItem = (label: string, which: Parameters<typeof tabsToClose>[3]) => {
    const ids = closing(which);
    return { label, run: () => app.closeTabs(ids), disabled: ids.length === 0 };
  };
  const pinned = isPinned(layout, id);
  const holderIndex = holder ? layout.groups.indexOf(holder) : -1;
  const shownGroups = groupsAllowed(app.state.width);
  return [
    { label: "Close", run: () => app.close(id) },
    closeItem("Close others", "others"),
    closeItem("Close all", "all"),
    closeItem("Close tabs to the right", "right"),
    closeItem("Close unmodified tabs", "unmodified"),
    reopenItem(app),
    { label: pinned ? "Unpin tab" : "Pin tab", separated: true, run: () => app.pinTab(id, !pinned) },
    {
      label: "Split right",
      hint: comboLabel(bindingOf("splitRight", changedOn(app.state.settings)), isMac()),
      separated: true,
      run: () => app.split(id),
      disabled: layout.groups.length >= groupsAllowed(app.state.width) || !holder || holder.tabs.length < 2,
    },
    // To a group beside this one, when the window shows them side by side.
    ...(holderIndex > 0 && holderIndex < shownGroups
      ? [{ label: "Move to the group on the left", run: () => app.setLayout(moveToGroup(layout, id, holderIndex - 1)) }]
      : []),
    ...(holderIndex >= 0 && holderIndex + 1 < Math.min(layout.groups.length, shownGroups)
      ? [{ label: "Move to the group on the right", run: () => app.setLayout(moveToGroup(layout, id, holderIndex + 1)) }]
      : []),
    { label: "Unsplit", run: () => app.unsplit(holderIndex), disabled: layout.groups.length < 2 || holderIndex < 0 },
    ...(layout.groups.length > 2 ? [{ label: "Unsplit all", run: () => app.unsplit("all") }] : []),
  ];
}

/** The ids that tie an editor group's selected tab and its panel together. */
export const tabDomId = (group: number, index: number) => `group-${group}-tab-${index}`;
export const panelDomId = (group: number) => `group-${group}-panel`;

/** A heading for a tab whose view has none of its own, for a screen reader's list of headings. */
export function TabHeading(p: { tab: Tab }) {
  return <h2 class="sr">{useTabTitle(p.tab).title}</h2>;
}

export function GroupTab(p: { tab: Tab; group: number; index: number; selected: boolean; focused: boolean }) {
  const app = useApp();
  useAppPick("layout");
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
        pinned={isPinned(app.state.layout, id)}
        {...fileTabNames(p.tab, app.state.layout.groups[p.group]?.tabs ?? [])}
        selected={p.selected}
        focusedGroup={p.focused}
        waiting={t.waiting}
        mark={t.mark}
        unsaved={t.unsaved}
        conflict={t.conflict}
        id={tabDomId(p.group, p.index)}
        controls={panelDomId(p.group)}
        onSelect={() => app.focus(p.group, p.index)}
        onClose={() => app.close(id)}
      />
      {menu.node}
    </div>
  );
}

/** A tab of the one group a narrow window draws. */
export function MergedTab({ tab, selected, strip }: { tab: Tab; selected: boolean; strip: readonly Tab[] }) {
  const app = useApp();
  const menu = useMenu();
  const t = useTabTitle(tab);
  return (
    <div role="none" class={t.conflict ? "tab-wrap is-conflict" : "tab-wrap"} onContextMenu={(e) => menu.open(e, tabMenu(app, tab, strip))}>
      <TabControl title={t.title} pinned={isPinned(app.state.layout, tabId(tab))} {...fileTabNames(tab, strip)} selected={selected} focusedGroup waiting={t.waiting} mark={t.mark} onClose={() => app.close(tabId(tab))} />
      {menu.node}
    </div>
  );
}

/**
 * A group's row of tabs. The wheel scrolls a strip too long for its group
 * sideways, and while tabs are out of sight a button at its end lists them
 * all, to pick one.
 */
export function TabRow(p: { tabs: readonly Tab[]; onSelect: (tab: Tab) => void; note?: ComponentChildren; children: ComponentChildren }) {
  const app = useApp();
  const menu = useMenu();
  const strip = useRef<HTMLDivElement>(null);
  const [over, setOver] = useState(false);
  useEffect(() => {
    const el = strip.current;
    if (!el) return;
    const measure = () => setOver(el.scrollWidth > el.clientWidth + 1);
    measure();
    const seen = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(measure);
    seen?.observe(el);
    return () => seen?.disconnect();
  }, [p.tabs.length]);
  const wheel = (e: WheelEvent) => {
    const el = strip.current;
    if (!el || Math.abs(e.deltaY) <= Math.abs(e.deltaX) || el.scrollWidth <= el.clientWidth) return;
    el.scrollLeft += e.deltaY;
    e.preventDefault();
  };
  return (
    <div class="tabs-row">
      <div class="tabs" role="tablist" aria-label="Open tabs" ref={strip} onWheel={wheel}>
        {p.children}
      </div>
      {over && (
        <button
          type="button"
          class="icon-btn tabs-all"
          aria-label={`All ${p.tabs.length} tabs`}
          title="All tabs"
          aria-haspopup="menu"
          aria-expanded={menu.isOpen}
          onClick={(e) => menu.open(e, p.tabs.map((t) => ({ label: tabTitle(app, t).title, run: () => p.onSelect(t) })))}
        >
          <span aria-hidden="true">⌄</span>
        </button>
      )}
      {p.note}
      {menu.node}
    </div>
  );
}
