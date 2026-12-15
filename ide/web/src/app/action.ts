// What a view's button is doing: whether its action runs, and why it last failed.
import { useRef, useState } from "preact/hooks";
import { useApp } from "./ctx.ts";
import { errorText } from "./errors.ts";

export interface Action<Doing> {
  /** What runs now, as run or attempt was told, or undefined when nothing does. */
  busy: Doing | undefined;
  /** Why the last run failed, until the next one starts. */
  error: string | undefined;
  setError(error: string | undefined): void;
  /**
   * Runs act and keeps its failure for the view to show. Says whether it
   * worked. While one runs, another is not started and says it did not work.
   */
  run(act: () => Promise<unknown>, doing?: Doing): Promise<boolean>;
  /** Runs act and has the window say its failure, for a view with no place to show one. */
  attempt(act: () => Promise<unknown>, doing?: Doing): Promise<boolean>;
}

/**
 * Runs one call of an action at a time: a call while one runs does nothing
 * and gives undefined. A view's busy flag shows once it draws again, and a
 * second click or key can come before that, on a slow link most of all; this
 * stops it at once, so a commit, merge or start is never sent twice.
 */
export function useOneAtATime(): <T>(act: () => Promise<T>) => Promise<T | undefined> {
  const running = useRef(false);
  return async (act) => {
    if (running.current) return undefined;
    running.current = true;
    try {
      return await act();
    } finally {
      running.current = false;
    }
  };
}

/**
 * Doing names the actions of a view that runs more than one, so each button knows whether it is the one waiting.
 * describe words a failure for a view that shows more than errorText does, such as git's own output.
 */
export function useAction<Doing = true>(describe?: (e: unknown) => string): Action<Doing> {
  const app = useApp();
  const [busy, setBusy] = useState<Doing>();
  const [error, setError] = useState<string>();
  const once = useOneAtATime();
  const during = async (doing: Doing | undefined, act: () => Promise<boolean>) =>
    (await once(async () => {
      setBusy(() => doing ?? (true as Doing));
      try {
        return await act();
      } finally {
        setBusy(undefined);
      }
    })) ?? false;
  return {
    busy,
    error,
    setError,
    run: (act, doing) =>
      during(doing, async () => {
        setError(undefined);
        try {
          await act();
          return true;
        } catch (e) {
          setError(describe ? describe(e) : errorText(e, app.machine));
          return false;
        }
      }),
    attempt: (act, doing) => during(doing, () => app.attempt(act)),
  };
}
