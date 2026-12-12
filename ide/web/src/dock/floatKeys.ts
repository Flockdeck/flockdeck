// Moving and sizing a floating pane from the keyboard: the way to do what its
// head and corner do under the pointer. The pane menu's Move and Resize start
// it; the arrows step the pane, Shift steps further, Enter keeps the new
// place and Esc puts the pane back.
import { createStore } from "../app/store.ts";
import type { PaneId, Rect } from "./model.ts";

export type FloatHow = "move" | "size";

/** The pane being moved or sized from the keyboard, if any. */
export const floatKeys = createStore<{ pane?: PaneId; how?: FloatHow }>({});

/** Starts moving or sizing pane from the keyboard. */
export function startFloatKeys(pane: PaneId, how: FloatHow): void {
  floatKeys.set({ pane, how });
}

export function stopFloatKeys(): void {
  floatKeys.set({});
}

// Steps in px: an arrow, and with Shift.
export const floatStep = 10;
export const floatBigStep = 50;
// The smallest a floating pane is sized, as its corner allows.
export const floatMin = { w: 240, h: 160 };
// How much of a moved pane stays in the window, so it can be found again.
const keptInView = 40;

const steps: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };

/**
 * The rect an arrow key gives r, moving it or sizing it from its corner,
 * within the window; undefined for any other key.
 */
export function keyedRect(r: Rect, key: string, big: boolean, how: FloatHow, win: { w: number; h: number }): Rect | undefined {
  const step = steps[key];
  if (!step) return undefined;
  const by = big ? floatBigStep : floatStep;
  const [dx, dy] = [step[0] * by, step[1] * by];
  if (how === "move") {
    const x = Math.max(0, Math.min(r.x + dx, win.w - keptInView));
    const y = Math.max(0, Math.min(r.y + dy, win.h - keptInView));
    return { ...r, x, y };
  }
  const w = Math.max(floatMin.w, Math.min(r.w + dx, win.w - r.x));
  const h = Math.max(floatMin.h, Math.min(r.h + dy, win.h - r.y));
  return { ...r, w, h };
}

/** What a screen reader is told of the pane's place or size as it changes. */
export function floatSaid(name: string, r: Rect, how: FloatHow, started: boolean): string {
  const now = how === "move" ? `${r.x} from the left, ${r.y} from the top` : `${r.w} by ${r.h} pixels`;
  if (!started) return now;
  return `${how === "move" ? "Moving" : "Resizing"} ${name}: ${now}. Arrow keys ${how === "move" ? "move it" : "size it"}, with Shift in bigger steps. Enter keeps it, Esc puts it back.`;
}
