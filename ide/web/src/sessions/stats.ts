import { useEffect, useState } from "preact/hooks";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Stats } from "./model.ts";

// The host samples only when asked, so asking stops when this is not shown.
export function useStats(): Stats[] | undefined {
  const app = useApp();
  const connected = useAppState().conn.status === "connected";
  const [stats, setStats] = useState<Stats[]>();
  useEffect(() => {
    if (!connected) return;
    let current = true;
    const read = () =>
      void app.transport.call("sessions.stats", {}).then(
        (r) => current && setStats(r.stats),
        () => current && setStats(undefined),
      );
    read();
    const timer = setInterval(read, 2000);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [connected]);
  return stats;
}
