// The providers as this window last read them, shared by every view that
// shows them.
import type { Provider, ProviderList } from "../../../proto/ts/proto.ts";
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

/** The providers, the built-in one first; empty until read or where they cannot be. */
export function useProviders(): Provider[] {
  return useProviderList().value?.providers ?? [];
}
