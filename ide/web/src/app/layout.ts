// Editor groups and their tabs, as plain values. At most three groups.
import type { PaneId } from "../dock/model.ts";
import type { LSPLocation } from "../../../proto/ts/proto.ts";

export type Tab =
  | { kind: "file"; path: string; checkout: string; line?: number; col?: number }
  | { kind: "session"; sessionId: string }
  | { kind: "sessionInfo"; sessionId: string }
  | { kind: "branchSummary"; sessionId: string }
  /** An earlier conversation, read only; title names the tab until it loads. */
  | { kind: "conversation"; projectId: string; conversationId: string; title?: string }
  | { kind: "newSession"; checkout?: string }
  | { kind: "projects" }
  | { kind: "signin" }
  | { kind: "signinHelp" }
  | { kind: "whatsNew" }
  | { kind: "trees" }
  | { kind: "team" }
  | { kind: "runs" }
  | { kind: "review"; checkout: string }
  | { kind: "merge"; checkout: string }
  | { kind: "settings" }
  | { kind: "log" }
  /** With commit, what that commit changed in the file. */
  | { kind: "diff"; path: string; checkout: string; commit?: string }
  /** The commits of a checkout, of a branch, or of one path, a file's or, with folder, a folder's. */
  | { kind: "gitLog"; checkout: string; ref?: string; path?: string; folder?: boolean }
  | { kind: "commit"; checkout: string; commit: string }
  | { kind: "stashes"; checkout: string }
  | { kind: "compare"; path: string; checkout: string }
  /**
   * The file at a branch or commit beside the working copy. No ref until one
   * is picked. With topAt, a file outside the checkout, by its path from the
   * top of the repository, beside itself at commit topAt: its working copy is
   * not read.
   */
  | { kind: "compareRef"; path: string; checkout: string; ref?: string; topAt?: string }
  | { kind: "fileAt"; path: string; checkout: string; ref: string }
  /** A file outside the project that a language server pointed to, by its absolute path, read only. */
  | { kind: "external"; path: string; line?: number; col?: number }
  /** The files of the working tree that differ from a branch or commit. No ref until one is picked. */
  | { kind: "compareTree"; checkout: string; ref?: string }
  /** The commits each of two branches has that the other does not. No branch until one is picked. */
  | { kind: "compareBranches"; checkout: string; a?: string; b?: string }
  /** Two files of a checkout, or with "" the file beside the clipboard's text. */
  | { kind: "compareFiles"; path: string; checkout: string; with: string }
  /** How the folder with differs from the folder at path. */
  | { kind: "compareFolders"; path: string; checkout: string; with: string }
  /** The commits that changed lines start to end of a file, as last committed. */
  | { kind: "lineHistory"; path: string; checkout: string; start: number; end: number }
  | { kind: "conflict"; path: string; checkout: string }
  | { kind: "history"; path: string; checkout: string }
  | { kind: "folderHistory"; path: string; checkout: string }
  /** A pane moved into the editor. */
  | { kind: "pane"; pane: PaneId }
  /** The search it was opened with, if any. */
  | { kind: "replace"; query?: string; caseSensitive?: boolean; wholeWord?: boolean; regex?: boolean };

export interface Group {
  tabs: Tab[];
  active: number;
  /** The ids of the tabs pinned, which come first and which Close others and Close all keep. */
  pinned?: string[];
}

export interface Layout {
  groups: Group[];
  focused: number;
  /** Relative widths of the groups. */
  ratios: number[];
}

const maxGroups = 3;

export const emptyLayout = (): Layout => ({ groups: [{ tabs: [], active: 0 }], focused: 0, ratios: [1] });

// not shown: a tab's id
export function tabId(t: Tab): string {
  switch (t.kind) {
    case "diff":
      return `${t.kind}:${t.checkout}:${t.path}` + (t.commit ? `@${t.commit}` : "");
    case "compareRef":
      return `${t.kind}:${t.checkout}:${t.path}` + (t.topAt ? `@top:${t.topAt}` : "");
    case "file":
    case "compare":
    case "conflict":
    case "history":
    case "folderHistory":
      return `${t.kind}:${t.checkout}:${t.path}`;
    case "gitLog":
      return `${t.kind}:${t.checkout}:${t.ref ?? ""}:${t.path ?? ""}`;
    case "commit":
      return `${t.kind}:${t.checkout}:${t.commit}`;
    case "compareTree":
    case "compareBranches":
      return `${t.kind}:${t.checkout}`;
    case "fileAt":
      return `${t.kind}:${t.checkout}:${t.path}@${t.ref}`;
    case "compareFiles":
    case "compareFolders":
      return `${t.kind}:${t.checkout}:${t.path}:${t.with}`;
    case "lineHistory":
      return `${t.kind}:${t.checkout}:${t.path}:${t.start}-${t.end}`;
    case "review":
    case "merge":
    case "stashes":
      return `${t.kind}:${t.checkout}`;
    case "session":
    case "sessionInfo":
    case "branchSummary":
      return `${t.kind}:${t.sessionId}`;
    case "pane":
      return `${t.kind}:${t.pane}`;
    case "conversation":
      return `${t.kind}:${t.projectId}:${t.conversationId}`;
    case "external":
      return `${t.kind}:${t.path}`;
    default:
      return t.kind;
  }
}

export const activeTab = (g: Group): Tab | undefined => g.tabs[g.active];

/** The name of a file outside the project, whose path may have either slash. */
export const externalName = (path: string) => path.slice(Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1);

/** The tab that shows a place a language server named: the file, or one outside the project, read only. */
export function locationTab(at: Pick<LSPLocation, "path" | "external" | "range">, checkout: string): Tab {
  const line = at.range.start.line + 1;
  const col = at.range.start.character + 1;
  return at.external ? { kind: "external", path: at.path, line, col } : { kind: "file", path: at.path, checkout, line, col };
}

/** The file a tab holds open to change: a file's, a conflict's, or the left of a file comparison. */
export const heldFile = (t: Tab): { path: string; checkout: string } | undefined =>
  t.kind === "file" || t.kind === "conflict" || t.kind === "compareFiles" ? { path: t.path, checkout: t.checkout } : undefined;

export function find(l: Layout, id: string): { group: number; index: number } | undefined {
  for (let group = 0; group < l.groups.length; group++) {
    const index = l.groups[group]!.tabs.findIndex((t) => tabId(t) === id);
    if (index >= 0) return { group, index };
  }
  return undefined;
}

const replace = (l: Layout, i: number, g: Group): Layout => ({ ...l, groups: l.groups.map((x, j) => (j === i ? g : x)) });

export function focusTab(l: Layout, group: number, index: number): Layout {
  return { ...replace(l, group, { ...l.groups[group]!, active: index }), focused: group };
}

// Sessions keep to one side and files to the other, when there is room.
const side = (t: Tab): "session" | "file" =>
  t.kind === "session" || t.kind === "sessionInfo" || t.kind === "branchSummary" || t.kind === "conversation" || t.kind === "newSession" || t.kind === "signin" ? "session" : "file";

/** Opens a tab, or focuses it where it already is. */
export function openTab(l: Layout, tab: Tab, allowed = maxGroups): Layout {
  const at = find(l, tabId(tab));
  if (at) {
    const g = l.groups[at.group]!;
    const tabs = g.tabs.map((t, i) => (i === at.index ? tab : t)); // a new line number wins
    return { ...replace(l, at.group, { ...g, tabs, active: at.index }), focused: at.group };
  }
  const want = side(tab);
  const holds = (g: Group) => g.tabs.length === 0 || side(activeTab(g)!) === want;
  let target = holds(l.groups[l.focused]!) ? l.focused : l.groups.findIndex(holds);
  if (target < 0) {
    if (l.groups.length < Math.min(allowed, 2)) {
      const group = { tabs: [tab], active: 0 };
      const groups = want === "session" ? [group, ...l.groups] : [...l.groups, group];
      return { groups, focused: want === "session" ? 0 : groups.length - 1, ratios: groups.map(() => 1) };
    }
    target = l.focused;
  }
  const g = l.groups[target]!;
  // Beside the tab on screen, but never among the pinned tabs.
  const index = g.tabs.length === 0 ? 0 : Math.max(g.active + 1, g.pinned?.length ?? 0);
  const tabs = [...g.tabs.slice(0, index), tab, ...g.tabs.slice(index)];
  return { ...replace(l, target, { ...g, tabs, active: index }), focused: target };
}

/** Removes empty groups, keeping at least one. */
function tidy(l: Layout): Layout {
  if (l.groups.every((g) => g.tabs.length > 0) || l.groups.length === 1) return l;
  const keep = l.groups.map((g, i) => ({ g, i })).filter(({ g }) => g.tabs.length > 0);
  if (keep.length === 0) return emptyLayout();
  const before = keep.filter(({ i }) => i < l.focused).length;
  return {
    groups: keep.map((k) => k.g),
    focused: Math.min(before, keep.length - 1),
    ratios: keep.map((k) => l.ratios[k.i] ?? 1),
  };
}

/**
 * A file tab without the place it was opened at, once the cursor is there.
 * Otherwise showing the tab again would take the cursor back to that place,
 * and opening the same place again would not move it.
 */
export function landTab(l: Layout, id: string): Layout {
  const at = find(l, id);
  const t = at && l.groups[at.group]!.tabs[at.index]!;
  if (!at || t?.kind !== "file" || (t.line === undefined && t.col === undefined)) return l;
  const g = l.groups[at.group]!;
  const tabs = g.tabs.map((x, i) => (i === at.index ? { kind: "file" as const, path: t.path, checkout: t.checkout } : x));
  return replace(l, at.group, { ...g, tabs });
}

export function closeTab(l: Layout, id: string): Layout {
  const at = find(l, id);
  if (!at) return l;
  const g = l.groups[at.group]!;
  const tabs = g.tabs.filter((_, i) => i !== at.index);
  const active = Math.max(0, g.active > at.index || g.active >= tabs.length ? g.active - 1 : g.active);
  const pinned = g.pinned?.filter((p) => p !== id);
  return tidy(replace(l, at.group, { tabs, active, ...(pinned?.length && { pinned }) }));
}

export const isPinned = (l: Layout, id: string): boolean => l.groups.some((g) => g.pinned?.includes(id));

/** Pins a tab, moving it after the group's other pinned tabs, or unpins it, moving it after them. */
export function pinTab(l: Layout, id: string, on: boolean): Layout {
  const at = find(l, id);
  if (!at) return l;
  const g = l.groups[at.group]!;
  const tab = g.tabs[at.index]!;
  const pinned = (g.pinned ?? []).filter((p) => p !== id);
  const next = on ? [...pinned, id] : pinned;
  const rest = g.tabs.filter((_, i) => i !== at.index);
  // Pinned tabs first, in the order pinned; this one goes at the end of them, or just after them.
  const firstFree = rest.filter((t) => pinned.includes(tabId(t))).length;
  const tabs = [...rest.slice(0, firstFree), tab, ...rest.slice(firstFree)];
  const group: Group = { tabs, active: firstFree };
  if (next.length) group.pinned = next;
  return { ...replace(l, at.group, group), focused: at.group };
}

/**
 * The tabs a strip's "Close ..." item closes, pinned ones aside: the others,
 * all, those to the right of a tab, or those with nothing unsaved.
 */
export function tabsToClose(l: Layout, strip: readonly Tab[], id: string, which: "others" | "all" | "right" | "unmodified", unsaved: (t: Tab) => boolean): string[] {
  const at = strip.findIndex((t) => tabId(t) === id);
  return strip
    .filter((t, i) => {
      const tid = tabId(t);
      if (isPinned(l, tid)) return false;
      if (which === "others") return tid !== id;
      if (which === "right") return i > at;
      if (which === "unmodified") return !unsaved(t);
      return true;
    })
    .map(tabId);
}

/** Puts a group's tabs into the group beside it, the one to its left unless it is the first. */
export function unsplit(l: Layout, group: number): Layout {
  if (l.groups.length < 2 || !l.groups[group]) return l;
  const into = group === 0 ? 1 : group - 1;
  const from = l.groups[group]!;
  const to = l.groups[into]!;
  const tabs = into < group ? [...to.tabs, ...from.tabs] : [...from.tabs, ...to.tabs];
  const shown = activeTab(from) ?? activeTab(to);
  const pinned = [...(to.pinned ?? []), ...(from.pinned ?? [])];
  const merged: Group = { tabs, active: Math.max(0, shown ? tabs.indexOf(shown) : 0) };
  if (pinned.length) merged.pinned = pinned;
  const groups = l.groups.map((g, i) => (i === into ? merged : g)).filter((_, i) => i !== group);
  return { groups, focused: into > group ? into - 1 : into, ratios: groups.map(() => 1) };
}

/** Every group's tabs in one group. */
export function unsplitAll(l: Layout): Layout {
  let out = l;
  while (out.groups.length > 1) out = unsplit(out, out.groups.length - 1);
  return { ...out, focused: 0 };
}

/**
 * Moves a tab to the end of another group, where it is shown and focused. Its
 * own group closes if it was the last tab there. Pinned, it stays pinned.
 */
export function moveToGroup(l: Layout, id: string, to: number): Layout {
  const at = find(l, id);
  if (!at || at.group === to || !l.groups[to]) return l;
  const from = l.groups[at.group]!;
  const tab = from.tabs[at.index]!;
  const pinned = from.pinned?.includes(id);
  const left = closeTab({ ...l, focused: to }, id);
  // closeTab drops an emptied group, so the target may now sit one to the left.
  const target = left.groups.length < l.groups.length && at.group < to ? to - 1 : to;
  const g = left.groups[target]!;
  const tabs = [...g.tabs, tab];
  const moved = replace(left, target, { ...g, tabs, active: tabs.length - 1 });
  return pinned ? pinTab({ ...moved, focused: target }, id, true) : { ...moved, focused: target };
}

/** Moves a tab into a new group to the right of its own. */
export function splitRight(l: Layout, id: string): Layout {
  const at = find(l, id);
  if (!at || l.groups.length >= maxGroups) return l;
  const g = l.groups[at.group]!;
  if (g.tabs.length < 2) return l;
  const tab = g.tabs[at.index]!;
  const rest = g.tabs.filter((_, i) => i !== at.index);
  const groups = [...l.groups];
  const pinned = g.pinned?.filter((p) => p !== tabId(tab));
  groups.splice(at.group, 1, { tabs: rest, active: Math.max(0, at.index - 1), ...(pinned?.length && { pinned }) }, { tabs: [tab], active: 0 });
  return { groups, focused: at.group + 1, ratios: groups.map(() => 1) };
}

/**
 * The layout as a window with room for n groups draws it: the groups past
 * the room are drawn as one, the last. Groups before `merged` are the
 * layout's own, at the same index. The stored layout is not changed, so a
 * window that grows again shows its groups as they were.
 */
export function fitGroups(l: Layout, n: number): { layout: Layout; merged: number } {
  const room = Math.max(1, n);
  if (l.groups.length <= room) return { layout: l, merged: l.groups.length };
  const keep = room - 1;
  const rest = l.groups.slice(keep);
  const tabs = rest.flatMap((g) => g.tabs);
  // The tab on show in the merged group: the focused group's, if it is one of them.
  const from = l.focused >= keep ? l.groups[l.focused]! : rest[0]!;
  const current = activeTab(from);
  const active = Math.max(0, current ? tabs.findIndex((t) => tabId(t) === tabId(current)) : 0);
  const ratios = [...l.ratios.slice(0, keep), l.ratios.slice(keep).reduce((a, b) => a + b, 0) || 1];
  return {
    layout: { groups: [...l.groups.slice(0, keep), { tabs, active }], focused: Math.min(l.focused, keep), ratios },
    merged: keep,
  };
}

export type Width = "wide" | "full" | "medium" | "narrow" | "phone";

/** Where there is room for one editor group and no tool window beside it. */
export const isSmall = (width: Width) => width === "narrow" || width === "phone";

/** The window's size, and whether its pointer is a finger. */
export interface Viewport {
  width: number;
  height: number;
  touch: boolean;
}

export const viewportOf = (w: Pick<Window, "innerWidth" | "innerHeight" | "matchMedia">): Viewport => ({
  width: w.innerWidth,
  height: w.innerHeight,
  touch: !!w.matchMedia?.("(pointer: coarse)").matches,
});

// A touch screen whose short side is under this is a phone, whichever way it is turned.
const phoneSide = 600;

/**
 * The layout a window gets, by its width. A phone turned on its side stays a
 * phone, and a window with a mouse, such as a desktop one at 200% zoom, keeps
 * the desk however narrow it is. A width alone, with nothing said of touch,
 * is a phone under 700 px.
 */
export function widthClass(view: number | Viewport): Width {
  const v = typeof view === "number" ? { width: view, height: view, touch: undefined } : view;
  if (v.touch && Math.min(v.width, v.height) < phoneSide) return "phone";
  const px = v.width;
  if (px >= 1920) return "wide";
  if (px >= 1440) return "full";
  if (px >= 1100) return "medium";
  if (px >= 700 || v.touch === false) return "narrow";
  return "phone";
}

export const groupsAllowed = (w: Width): number => (w === "wide" ? 3 : w === "full" || w === "medium" ? 2 : 1);

export const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n));

/** Restores a stored layout, or an empty one if it is not usable. */
export function parseLayout(json: string | null): Layout {
  try {
    const l = JSON.parse(json ?? "") as Layout;
    const ok = Array.isArray(l.groups) && l.groups.length > 0 && l.groups.length <= maxGroups &&
      l.groups.every((g) => Array.isArray(g.tabs) && g.tabs.every((t) => typeof t.kind === "string"));
    if (!ok) return emptyLayout();
    return {
      groups: l.groups.map((g) => {
        const ids = new Set(g.tabs.map(tabId));
        const pinned = Array.isArray(g.pinned) ? g.pinned.filter((p) => typeof p === "string" && ids.has(p)) : [];
        return { tabs: g.tabs, active: clamp(g.active | 0, 0, Math.max(0, g.tabs.length - 1)), ...(pinned.length && { pinned }) };
      }),
      focused: clamp(l.focused | 0, 0, l.groups.length - 1),
      ratios: l.groups.map((_, i) => l.ratios?.[i] || 1),
    };
  } catch {
    return emptyLayout();
  }
}
