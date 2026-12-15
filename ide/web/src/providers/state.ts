// The providers as this window last read them, shared by every view that
// shows them.
import { useEffect, useState } from "preact/hooks";
import type { Provider, ProviderList } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { errorText, failKind, type FailKind } from "../app/errors.ts";
import type { Loaded } from "../app/load.ts";

/**
 * The providers and presets: the one list the window keeps, which every view
 * shares and the host's providers.changed events keep current. Nothing is
 * read on a device that can only watch or from a host older than providers.
 */
export function useProviderList(): Loaded<ProviderList> {
  const app = useApp();
  const { providers } = useAppPick("providers", "conn");
  const [error, setError] = useState<string>();
  const [failed, setFailed] = useState<FailKind>("again");
  const again = async () => {
    try {
      await app.readProviders();
      setError(undefined);
    } catch (e) {
      setFailed(failKind(e));
      setError(errorText(e, app.machine));
    }
  };
  // A view shown before the first read, or after one failed, reads them.
  const conn = app.state.conn;
  useEffect(() => {
    if (!providers && conn.status === "connected") void again();
  }, [conn.status]);
  return {
    value: providers,
    error,
    failed,
    slow: false,
    setError,
    set: (v) => app.store.set((state) => ({ providers: typeof v === "function" ? v(state.providers) : v })),
    again,
  };
}

/** The providers, the built-in one first; empty until read or where they cannot be. */
export function useProviders(): Provider[] {
  return useProviderList().value?.providers ?? [];
}
