import { useEffect, useState } from "preact/hooks";
import type { AgentRole, TeamState } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import type { Transport } from "../net/transport.ts";

/**
 * Reads the team and follows its changes. A change that arrives before the
 * read is answered is newer than the answer, so the answer is then dropped.
 * Returns the function that stops following.
 */
export function followTeam(transport: Transport, set: (team: TeamState | undefined) => void): () => void {
  let changed = false;
  let stopped = false;
  transport.call("team.tree", {}).then(
    (t) => !changed && !stopped && set(t),
    () => !changed && !stopped && set(undefined),
  );
  const off = transport.on("team.changed", (t) => {
    changed = true;
    set(t);
  });
  return () => {
    stopped = true;
    off();
  };
}

/** The helpers and the open questions, as the host last said. */
export function useTeam(): TeamState | undefined {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const [team, setTeam] = useState<TeamState>();
  useEffect(() => {
    if (conn.status !== "connected") return;
    return followTeam(app.transport, setTeam);
  }, [conn.status]);
  return team;
}

/** The roles a new session may take: none when they cannot be read, undefined until the read is answered. */
export function useRoles(deps: unknown[] = [], skip = false): AgentRole[] | undefined {
  const app = useApp();
  return useLoad(() => app.transport.call("team.roles.list", {}).then((r) => r.roles, () => []), deps, { skip }).value;
}
