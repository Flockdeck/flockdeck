// What a view's button is doing: whether its action runs, and why it last failed.
import { useState } from "preact/hooks";
import { useApp } from "./ctx.ts";
import { errorText } from "./errors.ts";

export interface Action<Doing> {
  /** What runs now, as run or attempt was told, or undefined when nothing does. */
  busy: Doing | undefined;
  /** Why the last run failed, until the next one starts. */
  error: string | undefined;
  setError(error: string | undefined): void;
  /** Runs act and keeps its failure for the view to show. Says whether it worked. */
  run(act: () => Promise<unknown>, doing?: Doing): Promise<boolean>;
  /** Runs act and has the window say its failure, for a view with no place to show one. */
  attempt(act: () => Promise<unknown>, doing?: Doing): Promise<boolean>;
}

/**
 * Doing names the actions of a view that runs more than one, so each button knows whether it is the one waiting.
 * describe words a failure for a view that shows more than errorText does, such as git's own output.
 */
export function useAction<Doing = true>(describe?: (e: unknown) => string): Action<Doing> {
  const app = useApp();
  const [busy, setBusy] = useState<Doing>();
  const [error, setError] = useState<string>();
  const during = async (doing: Doing | undefined, act: () => Promise<boolean>) => {
    setBusy(() => doing ?? (true as Doing));
    try {
      return await act();
    } finally {
      setBusy(undefined);
    }
  };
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
