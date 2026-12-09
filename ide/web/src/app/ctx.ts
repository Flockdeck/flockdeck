import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Controller, State } from "./controller.ts";
import { latest } from "./latest.ts";
import { useStore } from "./store.ts";
import { bindingOf, comboLabel, type Shortcut } from "../settings/model.ts";

export const App = createContext<Controller>(null as unknown as Controller);
export const useApp = (): Controller => useContext(App);
export const useAppState = (): State => useStore(useApp().store);

/** Whether this much time has passed, so quick loads do not flash. */
export function useDelayed(ms = 300): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const t = setTimeout(() => setLate(true), ms);
    return () => clearTimeout(t);
  }, [ms]);
  return late;
}

/** Drops the late replies of a view's requests: see latest(). */
export function useLatest(): () => () => boolean {
  const requests = useMemo(latest, []);
  useEffect(() => requests.end, [requests]);
  return requests.ask;
}

/** Follows the window's width, and asks before unsaved text is lost with the page. */
export function useWindow(app: Controller): void {
  useEffect(() => {
    const onResize = () => app.resize(innerWidth);
    const onLeave = (e: BeforeUnloadEvent) => {
      if (app.buffers.dirty().length > 0) e.preventDefault();
    };
    addEventListener("resize", onResize);
    addEventListener("beforeunload", onLeave);
    return () => {
      removeEventListener("resize", onResize);
      removeEventListener("beforeunload", onLeave);
    };
  }, []);
}

/**
 * Counts the connections, so a terminal attaches again to each new one. A
 * replaced connection counts too, with no gap in between. While away the count
 * and the old text stay.
 */
export function useEpoch(conn: State["conn"]): number {
  const epoch = useRef(0);
  const was = useRef(conn);
  if (conn.status === "connected" && was.current !== conn) epoch.current++;
  was.current = conn;
  return epoch.current;
}

/** The keys an action has now, as written on screen. */
export function useKeys() {
  const { settings } = useAppState();
  return (id: Shortcut) => comboLabel(bindingOf(id, settings.shortcuts), isMac());
}

export const isMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
