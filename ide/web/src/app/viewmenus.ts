// The menus of the views on screen, for the command box: each view's menu for
// the row it has in hand (the one selected, else the view's own), so that
// whatever its menu offers can be found by name as well. useMenu registers
// them; a view with a menu need do nothing more.
import type { MenuItem } from "./bits.tsx";

/** A view's menu for its row in hand, and what that row is called, to show beside each item. */
export interface ViewMenu {
  what: string;
  items: MenuItem[];
}

const shown = new WeakMap<object, Set<() => ViewMenu | undefined>>();

/** Puts current among the window's view menus; the function returned takes it out. */
export function addViewMenu(app: object, current: () => ViewMenu | undefined): () => void {
  let set = shown.get(app);
  if (!set) shown.set(app, (set = new Set()));
  set.add(current);
  return () => set.delete(current);
}

/** The items of the menus of the views on screen, each with what its row is called. */
export function viewMenuItems(app: object): { what: string; item: MenuItem }[] {
  return [...(shown.get(app) ?? [])].flatMap((current) => {
    const m = current();
    return m ? m.items.map((item) => ({ what: m.what, item })) : [];
  });
}
