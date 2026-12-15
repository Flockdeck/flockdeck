// A terminal's own keys and gestures on the desktop: Ctrl and the wheel (Cmd
// on a Mac, or a pinch) make this window's text bigger or smaller, and
// Ctrl+Shift+C and Ctrl+Shift+V copy and paste, as in other terminals,
// leaving Ctrl+C and Ctrl+V to the program.

/** The smallest and largest text a terminal zooms to, in px. */
export const zoomMin = 8;
export const zoomMax = 32;

/** The zoom, in px over the setting, after a wheel step: up is bigger. */
export function zoomAfter(zoom: number, setting: number, deltaY: number): number {
  const px = Math.min(zoomMax, Math.max(zoomMin, setting + zoom + (deltaY < 0 ? 1 : -1)));
  return px - setting;
}

/** Whether a wheel event zooms rather than scrolls. */
export const zoomsBy = (e: { ctrlKey: boolean; metaKey: boolean }, mac: boolean) => e.ctrlKey || (mac && e.metaKey);

/**
 * The terminal's own keys a program in it never gets: copy and paste with
 * Ctrl+Shift+C and Ctrl+Shift+V off a Mac, where Cmd does them, and Find in
 * terminal with Ctrl+Shift+F, or Cmd+F on a Mac, as other terminals have it.
 */
export function terminalKey(e: { code: string; ctrlKey: boolean; shiftKey: boolean; altKey: boolean; metaKey: boolean }, mac: boolean): "copy" | "paste" | "find" | undefined {
  if (e.altKey) return undefined;
  if (mac) return e.metaKey && !e.ctrlKey && !e.shiftKey && e.code === "KeyF" ? "find" : undefined;
  if (!e.ctrlKey || !e.shiftKey || e.metaKey) return undefined;
  return e.code === "KeyC" ? "copy" : e.code === "KeyV" ? "paste" : e.code === "KeyF" ? "find" : undefined;
}

/** terminalKey's keys as the keyboard shortcuts list names them. */
export const terminalKeys = (mac: boolean): [string, string][] =>
  mac
    ? [["Cmd+F", "Find in terminal, in a terminal"]]
    : [
        ["Ctrl+Shift+C / Ctrl+Shift+V", "Copy or paste, in a terminal"],
        ["Ctrl+Shift+F", "Find in terminal, in a terminal"],
      ];
