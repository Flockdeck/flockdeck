// The debugger's step keys, which work from anywhere while a program is paused.
// Kept apart from the debug pane, which loads when it first shows.
import { useEffect } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { focusOf } from "../app/shortcuts.ts";
import { debugSteps } from "./debug.ts";

/**
 * F9, F8, F7 and Shift+F8 step the stopped program from anywhere in the
 * window but a terminal, whose program reads those keys itself.
 */
export function DebugKeys() {
  const app = useApp();
  useEffect(() => {
    const keys = Object.fromEntries(debugSteps.map((s) => [s.key, s.how]));
    const down = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.altKey || e.metaKey || focusOf(e.target as Element) === "terminal") return;
      const how = keys[(e.shiftKey ? "Shift+" : "") + e.key];
      if (!how || app.desk.debug.store.get().status?.state !== "stopped") return;
      e.preventDefault();
      e.stopPropagation();
      void app.desk.debug.step(how);
    };
    window.addEventListener("keydown", down, true);
    return () => window.removeEventListener("keydown", down, true);
  }, [app]);
  return null;
}
