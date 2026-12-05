import { useEffect, useState } from "preact/hooks";
import type { TeamState } from "../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../app/ctx.ts";

/** The helpers and the open questions, as the host last said. */
export function useTeam(): TeamState | undefined {
  const app = useApp();
  const { conn } = useAppState();
  const [team, setTeam] = useState<TeamState>();
  useEffect(() => {
    if (conn.status !== "connected") return;
    app.transport.call("team.tree", {}).then(setTeam, () => setTeam(undefined));
    return app.transport.on("team.changed", setTeam);
  }, [conn.status]);
  return team;
}
