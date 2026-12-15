// What a pane's Options menu does: Move to each other place, Move and Resize
// for a floating pane, Hide, and Reset layout. The keyboard's way to do what a drag does.
import { createContext } from "preact";
import type { MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { focusPane } from "../app/dockfocus.ts";
import { places, samePlace, type PaneId, type Place } from "./model.ts";
import { startFloatKeys } from "./floatKeys.ts";
import { panesOf } from "../desk/panes.ts";

/** The pane a view is drawn in, for its head's Options button. */
export const PaneContext = createContext<PaneId | undefined>(undefined);

/** Moves a pane and puts the focus in it where it lands. */
export function moveAndFocus(app: Controller, pane: PaneId, place: Place): void {
  app.movePane(pane, place);
  focusPane(pane);
}

/** The items of a pane's Options menu. */
export function paneMenu(app: Controller, pane: PaneId): MenuItem[] {
  const here = panesOf(app.state).place[pane];
  return [
    ...places.map((x) => ({
      label: `Move to ${x.label}`,
      hint: samePlace(x.place, here) ? "here" : undefined,
      disabled: samePlace(x.place, here),
      run: () => moveAndFocus(app, pane, x.place),
    })),
    // A floating pane moves and sizes from the keyboard too.
    ...(here.at === "float"
      ? [
          { label: "Move", separated: true, run: () => startFloatKeys(pane, "move") },
          { label: "Resize", run: () => startFloatKeys(pane, "size") },
        ]
      : []),
    { label: "Hide", separated: true, run: () => app.hidePane(pane) },
    { label: "Reset layout", run: () => app.resetLayout() },
  ];
}
