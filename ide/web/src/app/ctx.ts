import { createContext } from "preact";
import { useContext, useEffect, useMemo, useState } from "preact/hooks";
import type { Controller, State } from "./controller.ts";
import { latest } from "./latest.ts";
import { useStore } from "./store.ts";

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

export const isMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
