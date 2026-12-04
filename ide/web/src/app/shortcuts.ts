// The shortcuts of section 4b. A focused terminal gets every key except Alt+0
// to Alt+5, Alt+J and Alt+K.

export type Action =
  | { type: "commandBox" }
  | { type: "tool"; tool: "files" | "sessions" | "changes" | "worktrees" | "team" }
  | { type: "dock" }
  | { type: "waiting"; step: 1 | -1 }
  | { type: "save" }
  | { type: "help" }
  | { type: "escape" };

export interface Key {
  code: string;
  key: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  repeat?: boolean;
}

export type Focus = "terminal" | "editor" | "other";

const tools = ["files", "sessions", "changes", "worktrees", "team"] as const;

/** What a key press means, or undefined to leave it where it is. */
export function actionFor(e: Key, focus: Focus, mac: boolean): Action | undefined {
  // Match on the key code, so macOS Option does not type a symbol instead.
  if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    if (e.code === "Digit0") return { type: "dock" };
    const digit = /^Digit([1-5])$/.exec(e.code);
    if (digit) return { type: "tool", tool: tools[Number(digit[1]) - 1]! };
    if (e.code === "KeyJ") return { type: "waiting", step: 1 };
    if (e.code === "KeyK") return { type: "waiting", step: -1 };
    return undefined;
  }
  if (focus === "terminal") return undefined;
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  if (mod && !e.altKey && !e.shiftKey) {
    if (e.code === "KeyP") return { type: "commandBox" };
    if (e.code === "KeyS" && focus === "editor") return { type: "save" };
    return undefined;
  }
  if (e.ctrlKey || e.metaKey || e.altKey) return undefined;
  if (e.key === "F1") return { type: "help" };
  if (e.key === "Escape") return { type: "escape" };
  return undefined;
}

/** Reports the second of two Shift presses with nothing in between. */
export function doubleShift(window = 400): (e: Key, time: number) => boolean {
  let last = -Infinity;
  return (e, time) => {
    if (e.key !== "Shift" || e.repeat || e.ctrlKey || e.altKey || e.metaKey) {
      last = -Infinity;
      return false;
    }
    const twice = time - last <= window;
    last = twice ? -Infinity : time;
    return twice;
  };
}
