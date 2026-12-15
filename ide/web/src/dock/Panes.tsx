// The panes in their places: the dock areas at the left, right and bottom of
// the work area, the floating windows, and the targets shown while a pane is
// dragged. Each pane is drawn once (PaneLayer) and its element moved to the
// place that shows it (PaneSlot), so a move keeps its state.
import { Fragment } from "preact";
import { createPortal } from "preact/compat";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { Splitter } from "../app/bits.tsx";
import { ToolHeader } from "./ToolHeader.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Controller } from "../app/controller.ts";
import { activeTab, groupsAllowed, isSmall } from "../app/layout.ts";
import { fitGroups } from "../app/tabMoves.ts";
import { createStore, useStore } from "../app/store.ts";
import { FileTree } from "../files/Tree.tsx";
import { NeedsYou, SessionsTool } from "../sessions/Sessions.tsx";
import { Dock } from "../term/TerminalView.tsx";
import { ChangesTool, DebugDock, ReplaceTab, ResultsDock, ReviewTool, RunsTab, SettingsTab, StructureTool, TeamTool, TestsDock, Trees } from "../app/views.ts";
import { lazy } from "../app/lazy.tsx";
import { PaneHosts } from "./hosts.ts";
import { dropBox, dropPlace, floatRect, occupant, paneNames, placeLabel, samePlace, type Area, type Box, type PaneId, type Place, type Rect } from "./model.ts";
import { paneOfTab } from "./tabs.ts";
import { moveAndFocus, PaneContext } from "./Options.tsx";
import { floatKeys, floatSaid, keyedRect, stopFloatKeys } from "./floatKeys.ts";
import { Status } from "../controls/index.ts";
import "./panes.css";
import { panesOf } from "../desk/panes.ts";

// The search pane is the command box docked, loaded when it first shows.
const SearchPane = lazy(() => import("../search/CommandBox.tsx").then((m) => m.SearchPane));

// The tool windows' widths in px until dragged, as before panes could move.
const sideWidths: Partial<Record<PaneId, number>> = { review: 300, changes: 300, sessions: 320 };
const sideWidth = 262;
const mediumWidth = 220;
const bottomHeight = 160;
// The smallest an area can be dragged to, and the largest share of the window the bottom can take.
const minArea = 96;
const maxBottomShare = 0.6;

const areaNames: Record<Area, string> = { left: "Left panes", right: "Right panes", bottom: "Bottom panes" };

const hostsOf = new WeakMap<Controller, PaneHosts<PaneId>>();
const hosts = (app: Controller) => {
  let h = hostsOf.get(app);
  if (!h) hostsOf.set(app, (h = new PaneHosts<PaneId>(document)));
  return h;
};

function PaneView({ pane }: { pane: PaneId }) {
  switch (pane) {
    case "files":
      return <FileTree />;
    case "sessions":
      return <SessionsTool />;
    case "needs":
      return <NeedsYou />;
    case "changes":
      return <ChangesTool />;
    case "review":
      return <ReviewTool />;
    case "structure":
      return <StructureTool />;
    case "team":
      return <TeamTool />;
    case "terminal":
      return <Dock />;
    case "results":
      return <ResultsDock />;
    case "tests":
      return <TestsDock />;
    case "debug":
      return <DebugDock />;
    case "search":
      return <SearchPane />;
    case "replace":
      return <ReplacePane />;
    case "settings":
      return <SettingsTab />;
    case "trees":
      return <Trees />;
    case "runs":
      return <RunsTab />;
  }
}

// Panes that are pages in the editor, with no head of their own: outside it,
// they get one, to drag them by and for their Options.
const pageLike = new Set<PaneId>(["settings", "trees", "runs", "replace"]);

/** Replace in files, with the search it was last opened with. */
function ReplacePane() {
  const { replaceSearch } = useAppPick("replaceSearch");
  return <ReplaceTab key={JSON.stringify(replaceSearch)} tab={replaceSearch} />;
}

/** The panes in sight now: in a dock area, floating, or the open tab of an editor group. */
function usePanesInSight(): PaneId[] {
  const picked = useAppPick("panes", "layout", "width");
  const { layout, width } = picked;
  const panes = panesOf(picked);
  return useMemo(() => {
    const inEditor = fitGroups(layout, groupsAllowed(width)).layout.groups.flatMap((g) => {
      const t = activeTab(g);
      const p = t && paneOfTab(t);
      return p ? [p] : [];
    });
    return [...new Set([...panes.shown, ...inEditor])];
  }, [panes.shown, layout, width]);
}

/** Draws each pane in sight once, into its own element, wherever that element is. */
export function PaneLayer() {
  const app = useApp();
  const panes = panesOf(useAppPick("panes"));
  const inSight = usePanesInSight();
  // Keyed by pane, so that a change in their order, as a move makes, draws none again.
  return (
    <>
      {inSight.map((p) => (
        <Fragment key={p}>
          {createPortal(
            <PaneContext.Provider value={p}>
              {pageLike.has(p) && panes.place[p].at !== "editor" && <ToolHeader title={paneNames[p]} />}
              <PaneView pane={p} />
            </PaneContext.Provider>,
            hosts(app).of(p),
          )}
        </Fragment>
      ))}
    </>
  );
}

/** Where a pane shows: its element is moved in here, and its head starts a drag. */
export function PaneSlot(p: { pane: PaneId; style?: Record<string, string | number> }) {
  const app = useApp();
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => hosts(app).attach(p.pane, ref.current!), [p.pane]);
  useEffect(() => {
    const el = ref.current!;
    const down = (e: PointerEvent) => {
      const t = e.target as Element;
      if (e.button !== 0 || !t.closest(".tool-head, .dock-head") || t.closest("button, input, select, textarea, a, [role=tab], [role=separator]")) return;
      startDrag(app, p.pane, e);
    };
    el.addEventListener("pointerdown", down);
    return () => el.removeEventListener("pointerdown", down);
  }, [p.pane]);
  return <div ref={ref} class="pane" style={p.style} data-pane={p.pane} />;
}

/** A dock area: the pane in each half that shows one, split with a divider when both do. */
export function DockArea({ area }: { area: Area }) {
  const app = useApp();
  const picked = useAppPick("panes", "width");
  const { width } = picked;
  const panes = panesOf(picked);
  const box = useRef<HTMLElement>(null);
  const first = occupant(panes, area, 0);
  const second = occupant(panes, area, 1);
  const narrow = isSmall(width) && area !== "bottom";
  useEffect(() => {
    if (!narrow || !(first || second)) return;
    // Over the editor in a narrow window: a click outside closes it.
    const outside = (e: Event) => {
      const t = e.target as Element;
      if (!box.current?.contains(t) && !t.closest(".stripe-bar, .dialog, .menu, .pane-float")) app.hideArea(area);
    };
    document.addEventListener("pointerdown", outside, true);
    return () => document.removeEventListener("pointerdown", outside, true);
  }, [narrow, !!(first || second)]);
  if (!first && !second) return null;
  const side = area !== "bottom";
  const auto = side ? (width === "medium" ? mediumWidth : (sideWidths[(first ?? second)!] ?? sideWidth)) : bottomHeight;
  const px = panes.size[area] ?? auto;
  const ratio = panes.ratio[area];
  const both = !!first && !!second;
  const resize = (d: number) => {
    const sign = area === "right" || area === "bottom" ? -1 : 1;
    const max = side ? innerWidth : innerHeight * maxBottomShare;
    app.setPaneSize(area, Math.max(minArea, Math.min((panesOf(app.state).size[area] ?? auto) + sign * d, max)));
  };
  const splitAt = (d: number) => {
    const el = box.current;
    if (!el) return;
    const length = side ? el.clientHeight : el.clientWidth;
    if (length > 0) app.setPaneRatio(area, panesOf(app.state).ratio[area] + d / length);
  };
  const half = (pane: PaneId, share: number) => <PaneSlot pane={pane} style={{ flexGrow: share }} />;
  const Tag = side ? "aside" : "section";
  return (
    <Tag
      ref={box as never}
      class={(side ? "tool " : "") + `dock-area dock-area-${area}` + (narrow ? " is-over" : "")}
      style={side ? { width: `${px}px` } : { height: `${px}px` }}
      aria-label={areaNames[area]}
    >
      {!narrow && (
        <Splitter
          inside
          axis={side ? "x" : "y"}
          label={`${areaNames[area]} ${side ? "width" : "height"}`}
          now={px}
          min={minArea}
          max={side ? innerWidth : innerHeight * maxBottomShare}
          onDrag={resize}
          onReset={() => app.setPaneSize(area, undefined)}
        />
      )}
      {first && half(first, both ? ratio : 1)}
      {both && (
        <Splitter
          axis={side ? "y" : "x"}
          label={`${areaNames[area]} split`}
          now={Math.round(ratio * 100)}
          min={15}
          max={85}
          onDrag={splitAt}
          onReset={() => app.setPaneRatio(area, 0.5)}
        />
      )}
      {second && half(second, both ? 1 - ratio : 1)}
    </Tag>
  );
}

/** The floating panes, each a window over the app that its corner resizes and its head moves. */
export function Floats() {
  const panes = panesOf(useAppPick("panes"));
  return (
    <>
      {panes.shown
        .filter((p) => panes.place[p].at === "float")
        .map((p) => (
          <Float key={p} pane={p} />
        ))}
    </>
  );
}

function Float({ pane }: { pane: PaneId }) {
  const app = useApp();
  const panes = panesOf(useAppPick("panes"));
  const saved = floatRect(panes, pane, { w: innerWidth, h: innerHeight });
  // The rect while it is dragged, saved once the drag ends.
  const [moving, setMoving] = useState<Rect>();
  const r = moving ?? saved;
  const grab = (e: PointerEvent, how: "move" | "size") => {
    const t = e.target as Element;
    if (e.button !== 0) return;
    if (how === "move" && (!t.closest(".tool-head, .dock-head") || t.closest("button, input, select, textarea, a, [role=tab]"))) return;
    e.preventDefault();
    e.stopPropagation();
    const from = { x: e.clientX, y: e.clientY, r };
    let last = r;
    const move = (m: PointerEvent) => {
      const dx = m.clientX - from.x;
      const dy = m.clientY - from.y;
      last = how === "move" ? { ...from.r, x: from.r.x + dx, y: Math.max(0, from.r.y + dy) } : { ...from.r, w: Math.max(240, from.r.w + dx), h: Math.max(160, from.r.h + dy) };
      setMoving(last);
    };
    const up = () => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", up);
      app.setPaneFloat(pane, last);
      setMoving(undefined);
    };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
  };
  const keyed = useKeyedFloat(pane, saved, setMoving);
  return (
    <div
      ref={keyed.box}
      tabIndex={-1}
      class={keyed.on ? "pane-float is-keyed" : "pane-float"}
      role="region"
      aria-label={`${paneNames[pane]}, floating`}
      style={{ left: `${r.x}px`, top: `${r.y}px`, width: `${r.w}px`, height: `${r.h}px` }}
      onPointerDownCapture={(e) => grab(e, "move")}
    >
      <PaneSlot pane={pane} />
      <div class="pane-float-size" aria-hidden="true" onPointerDown={(e) => grab(e, "size")} />
      <Status text={keyed.said} />
    </div>
  );
}

/**
 * Moving or sizing a floating pane from the keyboard, once its menu's Move or
 * Resize starts it: the arrows step the rect drawn, Enter saves it, and Esc,
 * or the focus leaving the pane, puts it back. Each step is said.
 */
function useKeyedFloat(pane: PaneId, saved: Rect, draw: (r: Rect | undefined) => void) {
  const app = useApp();
  const mode = useStore(floatKeys);
  const how = mode.pane === pane ? mode.how : undefined;
  const box = useRef<HTMLDivElement>(null);
  const [said, setSaid] = useState<string>();
  useEffect(() => {
    if (!how) return;
    const el = box.current!;
    // What had the focus, the Options button as a rule, gets it back.
    const back = document.activeElement as HTMLElement | null;
    let r = saved;
    el.focus();
    setSaid(floatSaid(paneNames[pane], r, how, true));
    const end = (keep: boolean) => {
      removeEventListener("keydown", key, true);
      el.removeEventListener("focusout", left);
      if (keep) app.setPaneFloat(pane, r);
      draw(undefined);
      setSaid(keep ? `${paneNames[pane]} ${how === "move" ? "moved" : "resized"}.` : `${paneNames[pane]} put back.`);
      stopFloatKeys();
      // The pane keeps the focus while in the mode, so it is handed back
      // here, once the pane is drawn where it was saved.
      requestAnimationFrame(() => (back?.isConnected && back !== el && back !== document.body ? back : el.querySelector<HTMLElement>(".pane-options"))?.focus());
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Enter" || e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        return end(e.key === "Enter");
      }
      const next = keyedRect(r, e.key, e.shiftKey, how, { w: innerWidth, h: innerHeight });
      if (!next) return;
      e.preventDefault();
      e.stopPropagation();
      r = next;
      draw(r);
      setSaid(floatSaid(paneNames[pane], r, how, false));
    };
    const left = (e: FocusEvent) => {
      if (!el.contains(e.relatedTarget as Node | null)) end(false);
    };
    addEventListener("keydown", key, true);
    el.addEventListener("focusout", left);
    return () => {
      removeEventListener("keydown", key, true);
      el.removeEventListener("focusout", left);
    };
  }, [how]);
  return { box, on: !!how, said };
}

/* Dragging */

interface Drag {
  pane: PaneId;
  work: Box;
  place?: Place;
}

const drag = createStore<{ now?: Drag }>({});
// The distance in px a pointer moves before a press on a head becomes a drag.
const dragAfter = 5;

function startDrag(app: Controller, pane: PaneId, down: PointerEvent): void {
  const work = document.querySelector(".work")?.getBoundingClientRect();
  if (!work) return;
  let started = false;
  const move = (e: PointerEvent) => {
    if (!started && Math.hypot(e.clientX - down.clientX, e.clientY - down.clientY) < dragAfter) return;
    started = true;
    const place = dropPlace(e.clientX, e.clientY, work);
    const now = drag.get().now;
    if (!now || now.place?.at !== place?.at || (now.place && place && !samePlace(now.place, place))) drag.set({ now: { pane, work, place } });
  };
  const end = (drop: boolean) => {
    removeEventListener("pointermove", move);
    removeEventListener("pointerup", up);
    removeEventListener("keydown", key, true);
    const place = drag.get().now?.place;
    drag.set({ now: undefined });
    if (drop && started && place && !samePlace(place, panesOf(app.state).place[pane])) moveAndFocus(app, pane, place);
  };
  const up = () => end(true);
  const key = (e: KeyboardEvent) => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    end(false);
  };
  addEventListener("pointermove", move);
  addEventListener("pointerup", up);
  addEventListener("keydown", key, true);
}

/** While a pane is dragged, where it would land, drawn over the work area. */
export function DropTargets() {
  const { now } = useStore(drag);
  if (!now) return null;
  const b = now.place && dropBox(now.place, now.work);
  return (
    <div class="drop-targets" aria-hidden="true">
      {b && (
        <div class="drop-target" style={{ left: `${b.left}px`, top: `${b.top}px`, width: `${b.right - b.left}px`, height: `${b.bottom - b.top}px` }}>
          {now.place && placeLabel(now.place)}
        </div>
      )}
    </div>
  );
}

/** For a test: the drag under way. */
export const dragging = () => drag.get().now;
