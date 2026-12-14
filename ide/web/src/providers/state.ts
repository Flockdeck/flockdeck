// The providers as this window last read them, shared by every view that
// shows them, and the status of each server Flockdeck runs.
import { useEffect, useState } from "preact/hooks";
import type { Provider, ProviderList, ProviderStatus } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { hostHas } from "../app/hostcaps.ts";
import { useLoad, type Loaded } from "../app/load.ts";

/**
 * The providers and presets: the one list the window keeps, which every view
 * shares and the host's providers.changed events keep current. Nothing is
 * read on a device that can only watch or from a host older than providers.
 */
export function useProviderList(): Loaded<ProviderList> {
  const app = useApp();
  const { providers } = useAppPick("providers", "conn");
  const [error, setError] = useState<string>();
  const again = async () => {
    try {
      await app.readProviders();
      setError(undefined);
    } catch (e) {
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
    setError,
    set: (v) => app.store.set((state) => ({ providers: typeof v === "function" ? v(state.providers) : v })),
    again,
  };
}

/**
 * Where the server Flockdeck runs for p is, kept up to date by the host's
 * provider.status events. Only an Ollama provider has one.
 */
export function useProviderStatus(p: Pick<Provider, "id" | "kind"> | undefined): Loaded<ProviderStatus> {
  const app = useApp();
  const id = p?.kind === "ollama" ? p.id : undefined;
  const status = useLoad(() => app.transport.call("providers.status", { id: id! }), [id], { skip: !id || app.watchOnly || !hostHas(app, "providers") });
  useEffect(() => (id ? app.transport.on("provider.status", (st) => st.id === id && status.set(st)) : undefined), [id]);
  return status;
}

/** The providers, the built-in one first; empty until read or where they cannot be. */
export function useProviders(): Provider[] {
  return useProviderList().value?.providers ?? [];
}
