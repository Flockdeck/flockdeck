// Where the desktop window's panes are and which show, saved on this device.
// The desk owns them, so a phone, which has no panes, never loads them.
import type { State } from "../app/controller.ts";
import { clamp, find, isSmall, tabId, type Tab } from "../app/layout.ts";
import { parseJSON, type Storage } from "../app/storage.ts";
import type { Store } from "../app/store.ts";
import { defaultPanes, hide, hideArea, isShown, moveTo, paneIds, parsePanes, serialPanes, setFloat, setRatio, setSize, show, type Area, type PaneId, type Panes, type Place, type Rect } from "../dock/state.ts";
import { paneOfTab, paneTab } from "../dock/tabs.ts";

const panesKey = "flockdeck.panes";

/** What the panes need of the window: its state, and its editor's tabs. */
export interface PanesHost {
  readonly store: Store<State>;
  readonly storage: Storage;
  open(tab: Tab): void;
  /** Closes a tab of the editor if it is open. */
  closeIfOpen(id: string): void;
}

/**
 * The panes as this device left them. Before panes could move, the sizes
 * were saved alone and Files showed on start. A narrow window starts with
 * none showing, since they would cover the editor.
 */
export function loadPanes(storage: Storage, small: boolean): Panes {
  const saved = storage.getItem(panesKey);
  if (saved !== null) {
    const ps = parsePanes(saved);
    return small ? { ...ps, shown: [] } : ps;
  }
  const sizes = (parseJSON(storage.getItem("flockdeck.sizes")) ?? {}) as { toolWidth?: number; dockHeight?: number; dockOpen?: boolean };
  const ps = defaultPanes(small ? [] : sizes.dockOpen ? ["files", "terminal"] : ["files"]);
  return setSize(setSize(ps, "left", sizes.toolWidth), "bottom", sizes.dockHeight);
}

/** The panes' state, read once the desk is attached; the desktop window draws nothing before. */
export function panesOf(s: Pick<State, "panes">): Panes {
  if (!s.panes) throw new Error("The panes are read by the desk (attachDesk) before they are used.");
  return s.panes;
}

export class DeskPanes {
  readonly #h: PanesHost;

  constructor(h: PanesHost) {
    this.#h = h;
    const { store, storage } = h;
    store.set({ panes: loadPanes(storage, isSmall(store.get().width)) });
  }

  get #panes(): Panes {
    return panesOf(this.#h.store.get());
  }

  #set(panes: Panes): void {
    if (panes === this.#h.store.get().panes) return;
    this.#h.store.set({ panes });
    this.#h.storage.setItem(panesKey, serialPanes(panes));
  }

  #inEditor(p: PaneId): boolean {
    return this.#panes.place[p].at === "editor";
  }

  /** The ids of the tabs of panes that live outside the editor, which a saved layout may still have. */
  movedOut(): string[] {
    return paneIds.filter((p) => !this.#inEditor(p)).map((p) => tabId(paneTab(p)));
  }

  /** Whether a pane is in sight: showing in its area or floating, or a tab of the editor. */
  shown(p: PaneId): boolean {
    return this.#inEditor(p) ? !!find(this.#h.store.get().layout, tabId(paneTab(p))) : isShown(this.#panes, p);
  }

  /** Shows a pane where it lives: in its dock area, floating, or as a tab of the editor. */
  show(p: PaneId): void {
    if (this.#inEditor(p)) this.#h.open(paneTab(p));
    else this.#set(show(this.#panes, p));
  }

  hide(p: PaneId): void {
    if (this.#inEditor(p)) this.#h.closeIfOpen(tabId(paneTab(p)));
    else this.#set(hide(this.#panes, p));
  }

  toggle(p: PaneId): void {
    if (this.shown(p)) this.hide(p);
    else this.show(p);
  }

  /** Hides the panes of a dock area. */
  hideArea(area: Area): void {
    this.#set(hideArea(this.#panes, area));
  }

  /** Moves a pane to a place and shows it there. Into the editor it becomes a tab; out of it, its tab closes. */
  move(p: PaneId, place: Place): void {
    if (this.#inEditor(p)) this.#h.closeIfOpen(tabId(paneTab(p)));
    this.#set(moveTo(this.#panes, p, place));
    if (place.at === "editor") this.#h.open(paneTab(p));
  }

  /**
   * Puts every pane back where it started, with Files showing, and closes the
   * tabs of panes moved into the editor. Returns what puts them back as they were.
   */
  reset(): () => void {
    const was = this.#panes;
    const tabs = paneIds.filter((p) => this.#inEditor(p) && this.shown(p));
    for (const p of paneIds) if (paneTab(p).kind === "pane") this.#h.closeIfOpen(tabId(paneTab(p)));
    this.#set(defaultPanes(isSmall(this.#h.store.get().width) ? [] : ["files"]));
    return () => {
      this.#set(was);
      for (const p of tabs) this.#h.open(paneTab(p));
    };
  }

  setSize(area: Area, px: number | undefined): void {
    this.#set(setSize(this.#panes, area, px === undefined || area === "bottom" ? px : clamp(px, 200, 480)));
  }

  setRatio(area: Area, share: number): void {
    this.#set(setRatio(this.#panes, area, share));
  }

  setFloat(p: PaneId, r: Rect): void {
    this.#set(setFloat(this.#panes, p, r));
  }

  /**
   * Where a tab opens: false when it is a pane that lives outside the editor,
   * which shows there instead.
   */
  opensInEditor(tab: Tab): boolean {
    const pane = paneOfTab(tab);
    if (!pane || this.#inEditor(pane)) return true;
    this.show(pane);
    return false;
  }

  /** After a tab opened: in a narrow window the side panes cover the editor. */
  opened(): void {
    if (this.#h.store.get().width === "narrow") this.#set(hideArea(hideArea(this.#panes, "left"), "right"));
  }

  /** Settings in the editor uses the full width, so the default Files pane closes. */
  settingsOpened(): void {
    if (this.#inEditor("settings")) this.#set(hide(this.#panes, "files"));
  }

  /** A window made narrow closes its panes, which would cover the editor. */
  narrowed(): void {
    this.#set({ ...this.#panes, shown: [] });
  }
}
