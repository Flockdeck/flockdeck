// The providers as this window last read them, shared by every view that
// shows them.
import { useEffect } from "preact/hooks";
import type { Provider, ProviderList, ProviderStatus } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { useLoad, type Loaded } from "../app/load.ts";

/**
 * The providers and presets. Nothing is read on a device that can only watch,
 * whose host will not list them, or from a host older than providers.
 */
export function useProviderList(): Loaded<ProviderList> {
  const app = useApp();
  return useLoad(() => app.transport.call("providers.list", {}), [], { skip: app.watchOnly || !hostHas(app, "providers"), share: "providers.list" });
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
