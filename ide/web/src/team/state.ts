import { useEffect } from "preact/hooks";
import { createStore, useStore } from "../app/store.ts";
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

/**
 * The team as a window knows it: one read and one following of its changes,
 * shared by every view that shows it, while any of them is drawn.
 */
class SharedTeam {
  /** later: the asks put off in this window, which its dialog no longer shows; Team still lists them. */
  readonly store = createStore<{ team?: TeamState | undefined; later: ReadonlySet<string> }>({ later: new Set() });

  /** Puts an ask off: the dialog goes, and the helper waits in Team for an answer. */
  putOff(id: string): void {
    this.store.set((s) => ({ later: new Set([...s.later, id]) }));
  }
  #users = 0;
  #stop: (() => void) | undefined;

  /** Follows the team for one view; the returned function lets it go. */
  use(transport: Transport): () => void {
    if (this.#users++ === 0) this.#stop = followTeam(transport, (team) => this.store.set({ team }));
    return () => {
      if (--this.#users > 0) return;
      this.#stop?.();
      this.#stop = undefined;
    };
  }
}

const shared = new WeakMap<object, SharedTeam>();

/** The window's shared team: the same for every view of one app. */
export function sharedTeam(app: object): SharedTeam {
  let t = shared.get(app);
  if (!t) shared.set(app, (t = new SharedTeam()));
  return t;
}

/** The helpers and the open questions, as the host last said. */
export function useTeam(): TeamState | undefined {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const team = sharedTeam(app);
  const { team: state } = useStore(team.store);
  useEffect(() => {
    if (conn.status !== "connected") return;
    return team.use(app.transport);
  }, [conn.status]);
  return state;
}

/** The roles a new session may take: none when they cannot be read, undefined until the read is answered. */
/** A new session's choice of role: none, or one of the project's. */
export const roleOptions = (roles: readonly AgentRole[]) => [{ value: "", label: "No role" }, ...roles.map((r) => ({ value: r.id, label: r.name }))];

export function useRoles(deps: unknown[] = [], skip = false): AgentRole[] | undefined {
  const app = useApp();
  return useLoad(() => app.transport.call("team.roles.list", {}).then((r) => r.roles, () => []), deps, { skip }).value;
}
