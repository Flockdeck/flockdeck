// A very small observable value, and the hook that reads it.
import { useLayoutEffect, useRef, useState } from "preact/hooks";

export interface Store<T> {
  get(): T;
  set(patch: Partial<T> | ((state: T) => Partial<T>)): void;
  subscribe(listener: () => void): () => void;
}

export function createStore<T extends object>(initial: T): Store<T> {
  let state = initial;
  const listeners = new Set<() => void>();
  return {
    get: () => state,
    set(patch) {
      const p = typeof patch === "function" ? patch(state) : patch;
      state = { ...state, ...p };
      listeners.forEach((l) => l());
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
}

// While views are held, a store's change redraws no view: each view that
// would have looked is noted, once, and looks when they are let go. A hidden
// window holds them: its title, icon and badge follow the store themselves.
let held: Set<() => void> | undefined;
const holding = new Set<(held: boolean) => void>();

/** Holds views' redraws until releaseViews. */
export function holdViews(): void {
  if (held) return;
  held = new Set();
  holding.forEach((l) => l(true));
}

/** Lets held views look at their stores again, each once. */
export function releaseViews(): void {
  const due = held;
  if (!due) return;
  held = undefined;
  due.forEach((look) => look());
  holding.forEach((l) => l(false));
}

/** Tells listener when views are held and let go, for what else waits while they are. Returns the unsubscribe. */
export function watchHold(listener: (held: boolean) => void): () => void {
  holding.add(listener);
  return () => void holding.delete(listener);
}

const whenShown = (look: () => void) => () => (held ? void held.add(look) : look());

export function useStore<T extends object>(store: Store<T>): T {
  const [, setTick] = useState(0);
  const seen = store.get();
  useLayoutEffect(() => {
    const check = () => setTick((n) => n + 1);
    const off = store.subscribe(whenShown(check));
    if (store.get() !== seen) check();
    return off;
  }, [store]);
  return store.get();
}

/** Whether two values are the same, or objects or arrays with the same own values. */
export function shallowEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== "object" || typeof b !== "object" || !a || !b) return false;
  const ka = Object.keys(a);
  if (ka.length !== Object.keys(b).length) return false;
  return ka.every((k) => Object.is((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]));
}

/**
 * Part of a store, redrawn only when that part changes: useStore redraws its
 * component on every change to the store, such as each caret move. same says
 * when two parts are alike enough not to draw again.
 */
export function useSelect<T extends object, R>(store: Store<T>, select: (state: T) => R, same: (a: R, b: R) => boolean = shallowEqual): R {
  const [, setTick] = useState(0);
  const latest = useCurrent(select);
  const value = select(store.get());
  const shown = useCurrent(value);
  useLayoutEffect(() => {
    const check = () => {
      if (!same(latest.current(store.get()), shown.current)) setTick((n) => n + 1);
    };
    const off = store.subscribe(whenShown(check));
    check();
    return off;
  }, [store]);
  return value;
}

/**
 * A ref that holds this render's value, for handlers and effects made once
 * that must use the latest one, and for props that stay the same object.
 */
export function useCurrent<T>(value: T): { readonly current: T } {
  const ref = useRef(value);
  ref.current = value;
  return ref;
}
