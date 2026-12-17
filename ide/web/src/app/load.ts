// What a view reads from the host, kept while it is shown.
import { useEffect, useRef, useState } from "preact/hooks";
import { useCurrent } from "./store.ts";
import { coalesce, followGap, shared } from "./reads.ts";
import { useApp, useAppPick, useLatest } from "./ctx.ts";
import { errorText, failKind, type FailKind } from "./errors.ts";

export interface Loaded<T> {
  /** The last value read. A failed read keeps it, so a view can show both. */
  value: T | undefined;
  /** Why the last read failed. A read that works clears it. */
  error: string | undefined;
  /** What kind of failure the last one was, which says what can mend it. */
  failed: FailKind;
  /** Whether the read under way has waited the window's stillWaiting with no answer. It goes on: Try again starts another. */
  slow: boolean;
  setError(error: string | undefined): void;
  /** Puts in a value the view already has, such as the list an action replied with. A read already out is dropped. */
  set(value: T | ((was: T | undefined) => T)): void;
  /** Reads now. A reply to an earlier read that comes after it is dropped. */
  again(): Promise<void>;
}

export interface LoadOptions {
  /** Reads nothing while true, such as on a device that can only watch. */
  skip?: boolean;
  /**
   * Subscribes again to the host's events that make the value old, and
   * returns the unsubscribers. A burst of events reads once more, not once
   * each.
   */
  follow?: (again: () => void) => (() => void)[];
  /** Names the read, so that views reading the same thing at once share one call. */
  share?: string;
  /** While true, as when the view is scrolled away, events read nothing until it is false again. */
  paused?: boolean;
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
  const [failed, setFailed] = useState<FailKind>("again");
  const [slow, setSlow] = useState(false);
  const ask = useLatest();
  // An event that comes later reads with the view's latest read, not the one of its render.
  const reader = useCurrent(read);
  const share = useCurrent(options.share);
  const paused = useCurrent(options.paused);
  // An event that came while paused, to read for once shown.
  const missed = useRef(false);
  const again = async () => {
    // A new read drops the answer of the one before, if it ever comes.
    const wanted = ask();
    setSlow(false);
    const late = setTimeout(() => wanted() && setSlow(true), app.stillWaiting);
    try {
      const key = share.current;
      const found = await (key ? shared(app.transport, key, () => reader.current()) : reader.current());
      if (!wanted()) return;
      setValue(() => found);
      setError(undefined);
    } catch (e) {
      if (!wanted()) return;
      setFailed(failKind(e));
      setError(errorText(e, app.machine));
    } finally {
      clearTimeout(late);
      if (wanted()) setSlow(false);
    }
  };
  useEffect(() => {
    if (conn.status !== "connected" || options.skip) return;
    void again();
    missed.current = false;
    const events = coalesce(again, followGap);
    const offs = options.follow?.(() => (paused.current ? (missed.current = true) : events.soon())) ?? [];
    return () => {
      ask(); // a reply for what was shown before is not wanted
      events.stop();
      offs.forEach((off) => off());
    };
  }, [...deps, conn.status, options.skip]);
  // Shown again, it reads what it missed.
  useEffect(() => {
    if (options.paused || !missed.current || conn.status !== "connected" || options.skip) return;
    missed.current = false;
    void again();
  }, [options.paused]);
  // A value put in, as from an event or an action's reply, is newer than the
  // answer to a read already out, which is then dropped.
  const set = (v: T | ((was: T | undefined) => T)) => {
    ask();
    setSlow(false);
    setValue(v as T);
  };
  return { value, error, failed, slow, setError, set, again };
}
