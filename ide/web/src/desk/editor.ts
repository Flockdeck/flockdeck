// The editor's tabs and groups, saved per project on this device. The desk
// owns them, so a phone, which shows one screen at a time, never loads them.
import type { State } from "../app/controller.ts";
import { activeTab, emptyLayout, find, groupsAllowed, heldFile, tabId, type Layout, type Tab } from "../app/layout.ts";
import { closeTab, focusTab, landTab, openTab, parseLayout, pinTab, splitRight, unsplit, unsplitAll } from "../app/tabMoves.ts";
import type { Storage } from "../app/storage.ts";
import type { Store } from "../app/store.ts";
import { dropClipboard } from "../compare/clipboards.ts";
import { fileKey, isDirty, type Buffers, type FileRef } from "../files/buffers.ts";
import { within } from "../files/paths.ts";
import type { Place } from "../nav/places.ts";

const layoutKey = (id: string) => "flockdeck.layout." + id;

/** How many closed tabs Reopen closed tab keeps. */
const closedKept = 10;

/** What the tabs need of the window. */
export interface TabsHost {
  readonly store: Store<State>;
  readonly storage: Storage;
  readonly buffers: Buffers;
  fileRef(tab: { path: string; checkout: string }): FileRef;
  say(text: string): void;
  /** The ids of the tabs of panes that live outside the editor. */
  movedOut(): string[];
  /** A tab closed: what goes with it beyond the tab itself, such as the sign-in terminal. */
  tabClosed(tab: Tab): void;
}

export class EditorTabs {
  readonly #h: TabsHost;
  /** The tabs closed last in this project, newest first, that Reopen closed tab brings back. */
  #closed: Tab[] = [];

  constructor(h: TabsHost) {
    this.#h = h;
    // The project open before the desk was attached, as on a phone that
    // turns to the desktop layout, shows its saved tabs.
    const { projectId } = h.store.get();
    if (projectId) h.store.set({ layout: this.load(projectId) });
  }

  get #layout(): Layout {
    return this.#h.store.get().layout;
  }

  /** The layout saved for a project, without the tabs of panes moved out of the editor since; the closed tabs were the last project's. */
  load(id: string | undefined): Layout {
    this.#closed = [];
    const saved = id ? parseLayout(this.#h.storage.getItem(layoutKey(id))) : emptyLayout();
    return this.#h.movedOut().reduce(closeTab, saved);
  }

  set(layout: Layout): void {
    this.#h.store.set({ layout, cursor: undefined });
    const id = this.#h.store.get().projectId;
    if (id) this.#h.storage.setItem(layoutKey(id), JSON.stringify(layout));
  }

  isOpen(id: string): boolean {
    return !!find(this.#layout, id);
  }

  open(tab: Tab): void {
    this.#closed = this.#closed.filter((t) => tabId(t) !== tabId(tab));
    this.set(openTab(this.#layout, tab, groupsAllowed(this.#h.store.get().width)));
  }

  /** Opens a place without counting it as a jump. */
  show(p: Place): void {
    this.set(openTab(this.#layout, { kind: "file", ...p }, groupsAllowed(this.#h.store.get().width)));
  }

  /** A file tab's cursor is at the place it was opened at. */
  landed(tab: Tab): void {
    const layout = landTab(this.#layout, tabId(tab));
    if (layout !== this.#layout) this.set(layout);
  }

  closeIfOpen(id: string): void {
    if (this.isOpen(id)) this.set(closeTab(this.#layout, id));
  }

  /** Closes a compare tab once there is nothing left to choose, until the function returned is called. */
  closeSettledCompares(): () => void {
    const { buffers, store } = this.#h;
    let before = buffers.store.get().all;
    return buffers.store.subscribe(() => {
      const was = before;
      before = buffers.store.get().all;
      for (const [key, b] of Object.entries(was)) {
        if (!b.disk || before[key]?.disk || b.ref.projectId !== store.get().projectId) continue;
        this.closeIfOpen(tabId({ kind: "compare", path: b.ref.path, checkout: b.ref.checkout }));
      }
    });
  }

  /** A session that ended takes its tabs with it. */
  sessionGone(sessionId: string): void {
    for (const kind of ["session", "sessionInfo", "branchSummary"] as const) this.set(closeTab(this.#layout, tabId({ kind, sessionId })));
  }

  focus(group: number, index?: number): void {
    const l = this.#layout;
    const at = index ?? l.groups[group]!.active;
    if (l.focused === group && l.groups[group]!.active === at) return;
    this.set(focusTab(l, group, at));
  }

  split(id: string): void {
    this.set(splitRight(this.#layout, id));
  }

  /** Split right on the tab on screen, or says why it cannot. */
  splitFocused(): void {
    const l = this.#layout;
    const g = l.groups[l.focused];
    const tab = g && activeTab(g);
    if (!g || !tab) return;
    if (l.groups.length >= groupsAllowed(this.#h.store.get().width)) return this.#h.say(l.groups.length > 1 ? "The window has no room for another group." : "The window is too narrow to split.");
    if (g.tabs.length < 2) return this.#h.say("Split right needs another tab in the group, to leave behind.");
    this.split(tabId(tab));
  }

  pin(id: string, on: boolean): void {
    this.set(pinTab(this.#layout, id, on));
  }

  /** Puts the tabs of a group into the group beside it, or with all, every group's into one. */
  unsplit(group: number | "all"): void {
    this.set(group === "all" ? unsplitAll(this.#layout) : unsplit(this.#layout, group));
  }

  /** Closes tabs, asking once about those that hold unsaved text and closing the rest at once. */
  close(ids: readonly string[]): void {
    const asks: { id: string; key: string }[] = [];
    for (const id of ids) {
      const held = this.#held(id);
      const b = held && this.#h.buffers.get(held);
      if (b && isDirty(b)) asks.push({ id, key: held! });
      else this.#shut(id);
    }
    if (asks.length) this.#h.store.set({ dialog: { kind: "unsaved", keys: asks.map((a) => a.key), then: () => asks.forEach((a) => this.#shut(a.id)) } });
  }

  /** Whether a tab holds text not yet saved. */
  unsaved(tab: Tab): boolean {
    const held = this.#heldOnlyBy(tab);
    const b = held && this.#h.buffers.get(held);
    return !!b && isDirty(b);
  }

  closed(): readonly Tab[] {
    return this.#closed;
  }

  /** Opens a closed tab again, the one closed last unless told which. */
  reopenClosed(tab: Tab | undefined = this.#closed[0]): void {
    if (!tab) return this.#h.say("No closed tab to reopen.");
    this.open(tab);
  }

  #held(id: string): string | undefined {
    const at = find(this.#layout, id);
    return at && this.#heldOnlyBy(this.#layout.groups[at.group]!.tabs[at.index]!);
  }

  #shut(id: string): void {
    const at = find(this.#layout, id);
    if (!at) return;
    const tab = this.#layout.groups[at.group]!.tabs[at.index]!;
    // The sign-in tab goes with its terminal, which closes with it.
    if (tab.kind !== "signin") this.#closed = [tab, ...this.#closed.filter((t) => tabId(t) !== id)].slice(0, closedKept);
    const held = this.#heldOnlyBy(tab);
    if (held) this.#h.buffers.forget(held);
    dropClipboard(id);
    this.#h.tabClosed(tab);
    this.set(closeTab(this.#layout, id));
  }

  /**
   * The buffer of the file tab holds, if no other tab holds it too. The text
   * of a file, saved or not, is let go with the last tab that shows it.
   */
  #heldOnlyBy(tab: Tab): string | undefined {
    const file = heldFile(tab);
    if (!file) return undefined;
    const key = fileKey(this.#h.fileRef(file));
    const id = tabId(tab);
    const others = this.#layout.groups.some((g) => g.tabs.some((t) => tabId(t) !== id && heldFile(t) && fileKey(this.#h.fileRef(heldFile(t)!)) === key));
    return others ? undefined : key;
  }

  // The text of a file whose path is gone is let go with every tab of it.
  #forgetFile(tab: Tab): void {
    const file = heldFile(tab);
    if (file) this.#h.buffers.forget(fileKey(this.#h.fileRef(file)));
  }

  /**
   * A file or folder of a checkout was deleted, or renamed to `to`. Its tabs
   * close; a renamed file's editor opens again at the new name.
   */
  pathMoved(checkout: string, path: string, to?: string): void {
    const { buffers } = this.#h;
    let layout = this.#layout;
    const open = new Set(layout.groups.flatMap((g) => g.tabs.map(tabId)));
    for (const t of layout.groups.flatMap((g) => g.tabs)) {
      // What a commit changed stays as it was.
      // A comparison of what moved has nothing left to compare.
      if ((t.kind === "compareFiles" || t.kind === "compareFolders") && t.checkout === checkout && (within(t.path, path) || (t.with !== "" && within(t.with, path)))) {
        dropClipboard(tabId(t));
        if (t.kind === "compareFiles" && within(t.path, path)) this.#forgetFile(t);
        // The left file is still there, and its unsaved text stays in reach in its own tab.
        const b = t.kind === "compareFiles" && !within(t.path, path) ? buffers.get(fileKey(this.#h.fileRef(t))) : undefined;
        const own: Tab = { kind: "file", path: t.path, checkout };
        if (b && isDirty(b) && !open.has(tabId(own))) {
          const id = tabId(t);
          layout = { ...layout, groups: layout.groups.map((g) => ({ ...g, tabs: g.tabs.map((x) => (tabId(x) === id ? own : x)) })) };
          open.add(tabId(own));
        } else layout = closeTab(layout, tabId(t));
        continue;
      }
      const live = t.kind === "file" || t.kind === "compare" || t.kind === "compareRef" || (t.kind === "diff" && !t.commit) || t.kind === "conflict";
      if (!live || t.checkout !== checkout || !within(t.path, path)) continue;
      const renamed: Tab | undefined = to !== undefined && t.kind === "file" ? { kind: "file", path: to + t.path.slice(path.length), checkout } : undefined;
      // A renamed file keeps its place among the tabs, unless it is open there
      // already, and its editor's caret and undo go with it.
      if (renamed && !open.has(tabId(renamed))) {
        buffers.moved(fileKey(this.#h.fileRef(t)), fileKey(this.#h.fileRef(renamed)));
        const id = tabId(t);
        layout = { ...layout, groups: layout.groups.map((g) => ({ ...g, tabs: g.tabs.map((x) => (tabId(x) === id ? renamed : x)) })) };
        open.add(tabId(renamed));
      } else {
        this.#forgetFile(t);
        layout = closeTab(layout, tabId(t));
      }
    }
    this.set(layout);
  }

  /** A worktree's folder was removed: no tab stays open on it. */
  checkoutRemoved(path: string): void {
    let layout = this.#layout;
    for (const t of layout.groups.flatMap((g) => g.tabs)) {
      if (!("checkout" in t) || t.checkout !== path) continue;
      this.#forgetFile(t);
      layout = closeTab(layout, tabId(t));
    }
    this.set(layout);
  }

  /** Opens a branch's review: its diff with Confirm merge beside it, where there is room for another group. */
  openReview(checkout: string, open: (tab: Tab) => void): void {
    const merge: Tab = { kind: "merge", checkout };
    if (this.isOpen(tabId(merge))) return;
    open(merge);
    open({ kind: "review", checkout });
    if (this.#layout.groups.length < groupsAllowed(this.#h.store.get().width)) this.split(tabId(merge));
  }
}
