// The moves of the editor's tabs and groups: opening, closing, pinning,
// splitting and restoring a saved layout. Apart from layout.ts, so that the
// phone, which has no tabs, does not load them.
import { activeTab, clamp, emptyLayout, find, tabId, type Group, type Layout, type Tab } from "./layout.ts";

/** At most three groups. */
const maxGroups = 3;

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
