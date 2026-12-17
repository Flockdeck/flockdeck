// The status of a server Flockdeck runs for a provider, for the views that
// show it, which load on demand.
import { useEffect } from "preact/hooks";
import type { Provider, ProviderStatus } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { useLoad, type Loaded } from "../app/load.ts";
import { runsHere } from "./model.ts";

/**
 * Where the server Flockdeck runs for p is, kept up to date by the host's
 * provider.status events. Only a provider whose server runs on the machine
 * has one.
 */
export function useProviderStatus(p: Pick<Provider, "id" | "kind"> | undefined): Loaded<ProviderStatus> {
  const app = useApp();
  const id = runsHere(p?.kind) ? p!.id : undefined;
  const status = useLoad(() => app.transport.call("providers.status", { id: id! }), [id], { skip: !id || app.watchOnly || !hostHas(app, "providers") });
  useEffect(() => (id ? app.transport.on("provider.status", (st) => st.id === id && status.set(st)) : undefined), [id]);
  return status;
}
