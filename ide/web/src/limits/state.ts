// Whether the host's Anthropic sign-in has run out, kept up to date by the
// host's limits.changed events.
import { useEffect } from "preact/hooks";
import type { Limits } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { useLoad } from "../app/load.ts";

/** The limit now; nothing is read on a watch-only device or from a host older than limits. */
export function useLimits(): Limits | undefined {
  const app = useApp();
  const skip = app.watchOnly || !hostHas(app, "limits");
  const limits = useLoad(() => app.transport.call("limits.get", {}), [], { skip, share: "limits.get" });
  useEffect(() => (skip ? undefined : app.transport.on("limits.changed", (l) => limits.set(l))), [skip]);
  return limits.value;
}
