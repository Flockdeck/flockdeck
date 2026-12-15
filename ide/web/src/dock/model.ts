// Where each pane lives: a half of the left, right or bottom dock area, the
// editor as a tab, or a floating window. The state and its moves are in
// state.ts; here are the names, places and drop zones the dock draws with.
import { samePlace, type Half, type Panes, type PaneId, type Place, type Rect } from "./state.ts";

export * from "./state.ts";

export const paneNames: Record<PaneId, string> = {
  files: "Files",
  sessions: "Sessions",
  needs: "Needs you",
  changes: "Changes",
  review: "Review",
  structure: "Structure",
  team: "Team",
  terminal: "Terminal",
  results: "Problems",
  tests: "Tests",
  debug: "Debug",
  search: "Search",
  replace: "Replace in files",
  settings: "Settings",
  trees: "Worktrees",
  runs: "Run configurations",
};

/** The places a pane can move to, in the order the Move to menu lists them. */
export const places: { label: string; place: Place }[] = [
  { label: "Left top", place: { at: "left", half: 0 } },
  { label: "Left bottom", place: { at: "left", half: 1 } },
  { label: "Right top", place: { at: "right", half: 0 } },
  { label: "Right bottom", place: { at: "right", half: 1 } },
  { label: "Bottom left", place: { at: "bottom", half: 0 } },
  { label: "Bottom right", place: { at: "bottom", half: 1 } },
  { label: "Editor", place: { at: "editor" } },
  { label: "Float", place: { at: "float" } },
];

export const placeLabel = (place: Place): string => places.find((x) => samePlace(x.place, place))!.label;

/** Where a new floating pane opens in a window of that size: centred, a little over half of it. */
export function floatRect(ps: Panes, p: PaneId, win: { w: number; h: number }): Rect {
  const r = ps.float[p];
  if (r) return fitRect(r, win);
  const w = Math.round(Math.min(640, win.w * 0.6));
  const h = Math.round(Math.min(480, win.h * 0.6));
  return { x: Math.round((win.w - w) / 2), y: Math.round((win.h - h) / 2), w, h };
}

/** A rect kept within the window, so a float saved on a larger screen can still be reached. */
export function fitRect(r: Rect, win: { w: number; h: number }): Rect {
  const w = Math.min(r.w, win.w);
  const h = Math.min(r.h, win.h);
  return { x: Math.max(0, Math.min(r.x, win.w - w)), y: Math.max(0, Math.min(r.y, win.h - h)), w, h };
}

/** A rectangle on the page, as getBoundingClientRect gives it. */
export interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

// The drop zones' depth: a fifth of the work area's width at each side and a
// quarter of its height at the bottom, within these bounds in px.
const zone = (length: number, share: number) => Math.max(48, Math.min(200, length * share));

/** Where a pane dragged to (x, y) over the work area lands, or nowhere outside it. */
export function dropPlace(x: number, y: number, work: Box): Place | undefined {
  if (x < work.left || x > work.right || y < work.top || y > work.bottom) return undefined;
  const side = zone(work.right - work.left, 0.2);
  const low = zone(work.bottom - work.top, 0.25);
  const upper: Half = y < (work.top + work.bottom) / 2 ? 0 : 1;
  if (x < work.left + side) return { at: "left", half: upper };
  if (x > work.right - side) return { at: "right", half: upper };
  if (y > work.bottom - low) return { at: "bottom", half: x < (work.left + work.right) / 2 ? 0 : 1 };
  return { at: "editor" };
}

/** The part of the work area a drop place is drawn over while a pane is dragged there. */
export function dropBox(place: Place, work: Box): Box {
  const side = zone(work.right - work.left, 0.2);
  const low = zone(work.bottom - work.top, 0.25);
  const midY = (work.top + work.bottom) / 2;
  const midX = (work.left + work.right) / 2;
  const half = (b: Box, h: Half, axis: "x" | "y"): Box =>
    axis === "y" ? (h === 0 ? { ...b, bottom: midY } : { ...b, top: midY }) : h === 0 ? { ...b, right: midX } : { ...b, left: midX };
  switch (place.at) {
    case "left":
      return half({ ...work, right: work.left + side }, place.half, "y");
    case "right":
      return half({ ...work, left: work.right - side }, place.half, "y");
    case "bottom":
      return half({ ...work, top: work.bottom - low }, place.half, "x");
    default:
      return { left: work.left + side, top: work.top, right: work.right - side, bottom: work.bottom - low };
  }
}

export type StripeSide = "left" | "right";
export type StripeGroup = "top" | "bottom";

/**
 * Where a pane's stripe button is: on the side of the window the pane is
 * on, at the top for a side's panes and at the foot for the bottom's, the
 * bottom's right half on the right. A pane in the editor or floating keeps
 * its button at the left, in the group given.
 */
export function stripeSpot(place: Place, group: StripeGroup): { side: StripeSide; group: StripeGroup } {
  switch (place.at) {
    case "left":
      return { side: "left", group: "top" };
    case "right":
      return { side: "right", group: "top" };
    case "bottom":
      return { side: place.half === 0 ? "left" : "right", group: "bottom" };
    default:
      return { side: "left", group };
  }
}
