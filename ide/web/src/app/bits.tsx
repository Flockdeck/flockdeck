// Small pieces the views share.
import { useEffect, useRef, useState } from "preact/hooks";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import type { Dot } from "../sessions/model.ts";
import { isMac, useApp, useAppPick, useDelayed } from "./ctx.ts";
import { menuKey } from "./arrows.ts";
import { opener } from "../controls/opener.ts";
import { fieldOf } from "./fields.ts";
import { addViewMenu, type ViewMenu } from "./viewmenus.ts";

export function Loading(p: { text: string }) {
  // A status, so a screen reader says what is loading when it takes a while.
  return useDelayed() ? <Placeholder status>{p.text}</Placeholder> : null;
}

/** A state dot. Its shape differs by state, and it is named. */
export function StateDot({ state }: { state: Dot }) {
  return <span class={"dot dot-" + state} role="img" aria-label={state} />;
}

export interface MenuItem {
  label: string;
  run: () => void;
  disabled?: boolean;
  hint?: string;
  /** A line is drawn above it. */
  separated?: boolean;
  danger?: boolean;
  /** Only an Owner can use it: a Watch device's menu leaves it out. */
  owner?: boolean;
}

interface MenuAt {
  x: number;
  y: number;
  items: MenuItem[];
  /** A new menu for each open, so that one opened over another is placed again. */
  n: number;
  /** What a screen reader calls it, where nothing it was opened on says. */
  label?: string;
  /** With a filter, a field above the items narrows them by label; this names it. */
  filter?: string;
}

let opened = 0;

/** A popup menu. Arrows move, Enter chooses, Esc and a click outside close. */
function Menu({ at, onClose }: { at: MenuAt; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const items = q ? at.items.filter((i) => i.label.toLowerCase().includes(q)) : at.items;
  useEffect(() => {
    const back = opener();
    const el = box.current!;
    // Keep the menu inside the window.
    el.style.left = Math.max(0, Math.min(at.x, innerWidth - el.offsetWidth - 8)) + "px";
    el.style.top = Math.max(0, Math.min(at.y, innerHeight - el.offsetHeight - 8)) + "px";
    // The filter takes the focus, so typing narrows at once. With no item
    // enabled the menu itself takes it, so Esc reaches it.
    (el.querySelector<HTMLElement>(".menu-filter") ?? el.querySelector<HTMLElement>("button:not(:disabled)") ?? el).focus();
    const outside = (e: Event) => {
      if (!el.contains(e.target as Node)) onClose();
    };
    document.addEventListener("pointerdown", outside, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      if (el.contains(document.activeElement) || document.activeElement === document.body) back?.focus();
    };
  }, []);
  const onKeyDown = (e: KeyboardEvent) => {
    const buttons = [...box.current!.querySelectorAll<HTMLElement>("button:not(:disabled)")];
    // In the filter, Home and End move the caret, and Enter takes the first item left.
    if ((e.target as HTMLElement).classList.contains("menu-filter")) {
      if (e.key === "Home" || e.key === "End") return;
      if (e.key === "Enter") {
        e.preventDefault();
        return buttons[0]?.click();
      }
    }
    menuKey(e, buttons, onClose);
  };
  return (
    <div class="menu" role="menu" aria-label={at.label} tabIndex={-1} ref={box} onKeyDown={onKeyDown}>
      {at.filter !== undefined && (
        <input class="input menu-filter" aria-label={at.filter} placeholder="Filter" value={query} onInput={(e) => setQuery(e.currentTarget.value)} />
      )}
      {at.filter !== undefined && items.length === 0 && <span class="menu-empty muted">Nothing matches</span>}
      {items.map((item) => (
        <button
          key={item.label}
          type="button"
          role="menuitem"
          class={`row menu-item${item.separated ? " is-separated" : ""}${item.danger ? " is-bad" : ""}`}
          disabled={item.disabled}
          onClick={() => {
            onClose();
            item.run();
          }}
        >
          <span>{item.label}</span>
          {item.hint && <span class="muted">{item.hint}</span>}
        </button>
      ))}
    </div>
  );
}

/**
 * Where a menu opens for an event: at the pointer for a click, else by the
 * element it was opened on (the ContextMenu key and Shift+F10 send no
 * pointer). A tall element, such as a terminal, has it at its top.
 */
export function menuPlace(e: Event, anchor?: Element): { x: number; y: number } {
  const m = e as MouseEvent;
  if (e.type === "contextmenu" && (m.clientX > 0 || m.clientY > 0)) return { x: m.clientX, y: m.clientY };
  const el = anchor ?? (e.currentTarget instanceof Element ? e.currentTarget : e.target instanceof Element ? e.target : document.body);
  const r = el.getBoundingClientRect();
  return r.height > 64 ? { x: r.left + 8, y: r.top + 8 } : { x: r.left, y: r.bottom };
}

/**
 * A view's menu. A render that calls offer has the command box offer that
 * menu too, for the row the view has in hand, while the view is on screen; a
 * render that does not, as one that returns early, offers nothing.
 */
export function useMenu() {
  // A menu drawn outside the window, as in a test, has no controller.
  const app: { watchOnly: boolean } | null = useApp();
  const latest = useRef<() => ViewMenu | undefined>(undefined);
  latest.current = undefined;
  // The row in hand: the one last focused, or last opened a menu on, by its data-menu-key.
  const held = useRef<string | undefined>(undefined);
  const hold = (e: Event) => {
    const key = e.target instanceof Element ? e.target.closest("[data-menu-key]")?.getAttribute("data-menu-key") : undefined;
    if (key != null) held.current = key;
  };
  useEffect(() => (app ? addViewMenu(app, () => latest.current?.()) : undefined), [app]);
  const [at, setAt] = useState<MenuAt>();
  const show = (place: { x: number; y: number }, items: MenuItem[], label?: string, filter?: string) =>
    setAt({ ...place, items: app?.watchOnly ? items.filter((i) => !i.owner) : items, n: ++opened, label, ...(filter !== undefined && { filter }) });
  return {
    /** Shows items at a place, for a caller that has already handled the event. */
    show,
    /** Opens items for e. place overrides where, as for an editor's cursor. filter names a field that narrows the items. */
    open(e: Event, items: MenuItem[], place?: { x: number; y: number }, filter?: string) {
      // A text field gets its own menu, from ContextMenus.
      if (e.type === "contextmenu" && fieldOf(e.target)) return;
      hold(e);
      e.preventDefault();
      e.stopPropagation();
      // A menu shown inside its surface is not the surface.
      if (e.target instanceof Element && e.target.closest("[role=menu]")) return;
      show(place ?? menuPlace(e), items, undefined, filter);
    },
    node: at ? <Menu key={at.n} at={at} onClose={() => setAt(undefined)} /> : null,
    /** Whether the menu is open, for its button's aria-expanded. */
    isOpen: at !== undefined,
    /** Gives the menu the command box offers, for this render. */
    offer(current: () => ViewMenu | undefined) {
      latest.current = current;
    },
    /** The data-menu-key of the row in hand, for offer. */
    inHand: () => held.current,
    /** For the view's onFocusIn: a row focused is the row in hand. */
    hold,
  };
}

/**
 * A drag handle between two panes. Arrow keys move it too. A focusable
 * separator has to say where it is, so that a screen reader can announce it:
 * now is the size it sets, between min and max.
 */
export function Splitter(p: {
  axis: "x" | "y";
  label: string;
  /** Set to put the handle inside the pane at that edge, so that a landmark holds it. */
  inside?: boolean;
  now: number;
  min: number;
  max: number;
  onDrag: (delta: number) => void;
  onReset?: () => void;
}) {
  const last = useRef<number>(undefined);
  const pos = (e: PointerEvent) => (p.axis === "x" ? e.clientX : e.clientY);
  return (
    <div
      class={"split split-" + p.axis + (p.inside ? " split-inside" : "")}
      role="separator"
      tabIndex={0}
      aria-label={p.label}
      aria-orientation={p.axis === "x" ? "vertical" : "horizontal"}
      aria-valuenow={Math.round(p.now)}
      aria-valuemin={Math.round(p.min)}
      aria-valuemax={Math.round(Math.max(p.max, p.now))}
      onPointerDown={(e) => {
        e.preventDefault();
        last.current = pos(e);
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        if (last.current === undefined) return;
        p.onDrag(pos(e) - last.current);
        last.current = pos(e);
      }}
      onPointerUp={() => (last.current = undefined)}
      onDblClick={p.onReset}
      onKeyDown={(e) => {
        const back = p.axis === "x" ? "ArrowLeft" : "ArrowUp";
        const on = p.axis === "x" ? "ArrowRight" : "ArrowDown";
        if (e.key === back || e.key === on) {
          e.preventDefault();
          p.onDrag(e.key === on ? 16 : -16);
        }
        // Enter puts it back, as a double click does.
        if (e.key === "Enter" && p.onReset) {
          e.preventDefault();
          p.onReset();
        }
      }}
    />
  );
}

export async function copy(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

/** Copies text for a menu item, and says so when the browser refuses. */
export async function copyOrSay(text: string, say: (text: string) => void): Promise<boolean> {
  const ok = await copy(text);
  if (!ok) say("The browser did not allow copying.");
  return ok;
}

/** A menu item that copies text, below a line. copied runs once the text is on the clipboard. */
export const copyItem = (label: string, text: string, say: (text: string) => void, copied?: () => void): MenuItem => ({
  label,
  separated: true,
  run: () => void copyOrSay(text, say).then((ok) => ok && copied?.()),
});

/** What to do when the browser will not paste: the keys, or on a touch screen the keyboard's own paste. */
export const pasteHint = () =>
  globalThis.matchMedia?.("(pointer: coarse)")?.matches ? "The browser did not allow pasting. Paste from your keyboard instead." : `Press ${isMac() ? "Cmd" : "Ctrl"}+V to paste`;

/**
 * Reads the clipboard into put. Reading needs the browser's permission, and
 * some browsers cannot read it at all; then it says which keys paste.
 */
export function pasteOrSay(put: (text: string) => void, say: (text: string) => void): void {
  const read = navigator.clipboard?.readText;
  if (typeof read !== "function") return say(pasteHint());
  read.call(navigator.clipboard).then(put, () => say(pasteHint()));
}

/** Why the git status could not be read, with another try. Nothing when it could. */
export function StatusError() {
  const app = useApp();
  const { statusError } = useAppPick("statusError");
  if (!statusError) return null;
  return (
    <Banner tone="error" title="The changes could not be read">
      <pre class="output">{statusError}</pre>
      <Button small onClick={() => void app.refreshStatus()}>
        Retry
      </Button>
    </Banner>
  );
}
