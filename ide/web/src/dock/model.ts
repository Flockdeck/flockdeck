// Where each pane lives: a half of the left, right or bottom dock area, the
// editor as a tab, or a floating window. As plain values, as the editor's
// layout is, so that each move is a function of the one before.

export const paneIds = ["files", "sessions", "needs", "changes", "review", "structure", "team", "terminal", "results", "tests", "debug", "search", "replace", "settings", "trees", "runs"] as const;
export type PaneId = (typeof paneIds)[number];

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

export type Area = "left" | "right" | "bottom";
export const areas: readonly Area[] = ["left", "right", "bottom"];
/** The first or second half of a split area: the top or bottom of a side, the left or right of the bottom. */
export type Half = 0 | 1;

export type Place = { at: Area; half: Half } | { at: "editor" } | { at: "float" };

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Panes {
  place: Record<PaneId, Place>;
  /** The panes showing in a dock area or floating. A pane in the editor is a tab instead. */
  shown: PaneId[];
  /** The side areas' widths and the bottom's height in px, once dragged. */
  size: Partial<Record<Area, number>>;
  /** The first half's share of a split area. */
  ratio: Record<Area, number>;
  float: Partial<Record<PaneId, Rect>>;
}

const left: Place = { at: "left", half: 0 };
const bottom: Place = { at: "bottom", half: 0 };
const editor: Place = { at: "editor" };

/** Where each pane starts, and goes back to on Reset layout. */
export const homes: Record<PaneId, Place> = {
  files: left,
  sessions: left,
  needs: left,
  changes: left,
  review: left,
  structure: left,
  team: left,
  terminal: bottom,
  results: bottom,
  tests: bottom,
  debug: bottom,
  search: bottom,
  replace: editor,
  settings: editor,
  trees: editor,
  runs: editor,
};

export const defaultPanes = (shown: PaneId[] = []): Panes => ({ place: { ...homes }, shown, size: {}, ratio: { left: 0.5, right: 0.5, bottom: 0.5 }, float: {} });

export const samePlace = (a: Place, b: Place): boolean => a.at === b.at && (a.at === "editor" || a.at === "float" || a.half === (b as { half: Half }).half);

/** Whether a pane shows in a dock area or floats; a pane in the editor is asked of the editor's tabs. */
export const isShown = (ps: Panes, p: PaneId): boolean => ps.shown.includes(p);

/** The pane showing in a half of an area. */
export const occupant = (ps: Panes, at: Area, half: Half): PaneId | undefined => ps.shown.find((p) => samePlace(ps.place[p], { at, half }));

/** Shows a pane where it lives, in place of the one showing there. A pane in the editor is left to the editor. */
export function show(ps: Panes, p: PaneId): Panes {
  const place = ps.place[p];
  if (place.at === "editor" || isShown(ps, p)) return ps;
  const others = place.at === "float" ? ps.shown : ps.shown.filter((q) => !samePlace(ps.place[q], place));
  return { ...ps, shown: [...others, p] };
}

export function hide(ps: Panes, p: PaneId): Panes {
  return isShown(ps, p) ? { ...ps, shown: ps.shown.filter((q) => q !== p) } : ps;
}

export const toggle = (ps: Panes, p: PaneId): Panes => (isShown(ps, p) ? hide(ps, p) : show(ps, p));

/** Puts a pane in a new place and shows it there; to the editor, it leaves the docks. */
export function moveTo(ps: Panes, p: PaneId, place: Place): Panes {
  const moved = { ...ps, place: { ...ps.place, [p]: place }, shown: ps.shown.filter((q) => q !== p) };
  return show(moved, p);
}

/** Hides every pane of an area, as its close button or a narrow window does. */
export const hideArea = (ps: Panes, at: Area): Panes => ({ ...ps, shown: ps.shown.filter((q) => ps.place[q].at !== at) });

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

const clampRatio = (r: number) => Math.min(0.85, Math.max(0.15, r));

export const setRatio = (ps: Panes, at: Area, r: number): Panes => ({ ...ps, ratio: { ...ps.ratio, [at]: clampRatio(r) } });

/** Sets an area's size, or with undefined puts it back to its default. */
export function setSize(ps: Panes, at: Area, px: number | undefined): Panes {
  const size = { ...ps.size };
  if (px === undefined) delete size[at];
  else size[at] = px;
  return { ...ps, size };
}

export const setFloat = (ps: Panes, p: PaneId, r: Rect): Panes => ({ ...ps, float: { ...ps.float, [p]: r } });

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

const isPane = (v: unknown): v is PaneId => typeof v === "string" && (paneIds as readonly string[]).includes(v);

function parsePlace(v: unknown): Place | undefined {
  const o = v as { at?: unknown; half?: unknown } | null;
  if (!o || typeof o !== "object") return undefined;
  if (o.at === "editor" || o.at === "float") return { at: o.at };
  if ((o.at === "left" || o.at === "right" || o.at === "bottom") && (o.half === 0 || o.half === 1)) return { at: o.at, half: o.half };
  return undefined;
}

const num = (v: unknown): number | undefined => (typeof v === "number" && Number.isFinite(v) && v > 0 ? v : undefined);

/** A saved layout, with whatever is unreadable or from another version left at its default. */
export function parsePanes(json: string | null): Panes {
  const out = defaultPanes();
  let o: Record<string, unknown>;
  try {
    o = JSON.parse(json ?? "null") as Record<string, unknown>;
  } catch {
    return out;
  }
  if (!o || typeof o !== "object") return out;
  const place = (o.place ?? {}) as Record<string, unknown>;
  for (const p of paneIds) out.place[p] = parsePlace(place[p]) ?? out.place[p];
  const size = (o.size ?? {}) as Record<string, unknown>;
  const ratio = (o.ratio ?? {}) as Record<string, unknown>;
  for (const a of areas) {
    const px = num(size[a]);
    if (px !== undefined) out.size[a] = px;
    const r = num(ratio[a]);
    if (r !== undefined) out.ratio[a] = clampRatio(r);
  }
  const float = (o.float ?? {}) as Record<string, unknown>;
  for (const p of paneIds) {
    const r = float[p] as Partial<Rect> | undefined;
    if (r && [r.x, r.y].every((n) => typeof n === "number" && Number.isFinite(n)) && num(r.w) && num(r.h)) out.float[p] = { x: r.x!, y: r.y!, w: r.w!, h: r.h! };
  }
  // At most one pane in each half, as show() keeps it.
  for (const p of Array.isArray(o.shown) ? o.shown.filter(isPane) : []) if (!isShown(out, p)) out.shown = show(out, p).shown;
  return out;
}

export const serialPanes = (ps: Panes): string => JSON.stringify(ps);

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
