import { createContext } from "preact";
import { useContext, useEffect, useState } from "preact/hooks";
import type { Controller, State } from "./controller.ts";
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

export const isMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
