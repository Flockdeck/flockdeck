// What a view reads from the host, kept while it is shown.
import { useEffect, useState } from "preact/hooks";
import { useCurrent } from "./store.ts";
import { useApp, useAppPick, useLatest } from "./ctx.ts";
import { errorText } from "./errors.ts";

export interface Loaded<T> {
  /** The last value read. A failed read keeps it, so a view can show both. */
  value: T | undefined;
  /** Why the last read failed. A read that works clears it. */
  error: string | undefined;
  setError(error: string | undefined): void;
  /** Puts in a value the view already has, such as the list an action replied with. */
  set(value: T | ((was: T | undefined) => T)): void;
  /** Reads now. A reply to an earlier read that comes after it is dropped. */
  again(): Promise<void>;
}

export interface LoadOptions {
  /** Reads nothing while true, such as on a device that can only watch. */
  skip?: boolean;
  /** Subscribes again to the host's events that make the value old, and returns the unsubscribers. */
  follow?: (again: () => void) => (() => void)[];
}

/**
 * Reads with read when connected and when deps change. While away it reads
 * nothing, since every call would fail; it reads again on reconnect.
 */
export function useLoad<T>(read: () => Promise<T>, deps: unknown[], options: LoadOptions = {}): Loaded<T> {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const [value, setValue] = useState<T>();
  const [error, setError] = useState<string>();
  const ask = useLatest();
  // An event that comes later reads with the view's latest read, not the one of its render.
  const reader = useCurrent(read);
  const again = async () => {
    const wanted = ask();
    try {
      const found = await reader.current();
      if (!wanted()) return;
      setValue(() => found);
      setError(undefined);
    } catch (e) {
      if (wanted()) setError(errorText(e, app.machine));
    }
  };
  useEffect(() => {
    if (conn.status !== "connected" || options.skip) return;
    void again();
    const offs = options.follow?.(() => void again()) ?? [];
    return () => {
      ask(); // a reply for what was shown before is not wanted
      offs.forEach((off) => off());
    };
  }, [...deps, conn.status, options.skip]);
  return { value, error, setError, set: (v) => setValue(v as T), again };
}
