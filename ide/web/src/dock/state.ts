// The panes' state and the moves that change it, as plain values, as the
// editor's layout is, so that each move is a function of the one before. Apart
// from model.ts, so that the controller does not load what draws the dock.

export const paneIds = ["files", "sessions", "needs", "changes", "review", "structure", "team", "terminal", "results", "tests", "debug", "search", "replace", "settings", "trees", "runs"] as const;
export type PaneId = (typeof paneIds)[number];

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
