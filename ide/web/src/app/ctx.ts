import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Controller, State } from "./controller.ts";
import { latest } from "./latest.ts";
import { useSelect, useStore } from "./store.ts";
import { bindingOf, changedOn, comboLabel, onMac, type Shortcut } from "../settings/model.ts";

export const App = createContext<Controller>(null as unknown as Controller);
export const useApp = (): Controller => useContext(App);
/** All of the window's state: the component is drawn again on every change, such as each caret move. */
export const useAppState = (): State => useStore(useApp().store);

/**
 * The named parts of the window's state, drawn again only when one of them
 * changes. Use it in components that hold large parts of the page.
 */
export function useAppPick<K extends keyof State>(...keys: K[]): Pick<State, K> {
  return useSelect(useApp().store, (s) => {
    const picked = {} as Pick<State, K>;
    for (const k of keys) picked[k] = s[k];
    return picked;
  });
}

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
  epoch.current = nextEpoch(epoch.current, was.current, conn);
  was.current = conn;
  return epoch.current;
}

/**
 * What a change of connection means for the terminals held. After a drop the
 * window starts again; a socket replaced while connected loses only its
 * streams, so each terminal attaches again where it is.
 */
export function onConnection(was: State["conn"]["status"], now: State["conn"]["status"]): "clear" | "reattach" | undefined {
  if (now !== "connected") return undefined;
  return was === "connected" ? "reattach" : "clear";
}

/**
 * Rises when the window connects again after being away. A socket replaced
 * while connected keeps its terminals on screen (see terminals.ts).
 */
export const nextEpoch = (epoch: number, was: State["conn"], now: State["conn"]): number =>
  now.status === "connected" && was.status !== "connected" ? epoch + 1 : epoch;

/** The keys an action has now, as written on screen. */
export function useKeys() {
  const { settings } = useAppPick("settings");
  return (id: Shortcut) => comboLabel(bindingOf(id, changedOn(settings)), isMac());
}

export const isMac = onMac;
