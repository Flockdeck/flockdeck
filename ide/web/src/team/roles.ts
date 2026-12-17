// The project's roles, as a new session is offered them. Apart from the team's
// state, which the phone's list follows, so its first load has no reads of these.
import type { AgentRole } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";

/** A new session's choice of role: none, or one of the project's. */
export const roleOptions = (roles: readonly AgentRole[]) => [{ value: "", label: "No role" }, ...roles.map((r) => ({ value: r.id, label: r.name }))];

/** The roles a new session may take: none when they cannot be read, undefined until the read is answered. */
export function useRoles(deps: unknown[] = [], skip = false): AgentRole[] | undefined {
  const app = useApp();
  return useLoad(() => app.transport.call("team.roles.list", {}).then((r) => r.roles, () => []), deps, { skip }).value;
}
