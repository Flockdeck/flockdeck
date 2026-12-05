// The team of a project (d-team, x-team-start): who started whom, what a
// finished helper answered, the roles, and starting a team.
import { useEffect, useState } from "preact/hooks";
import type { AgentRole, Result } from "../../../proto/ts/proto.ts";
import { Button, Placeholder, TextArea } from "../controls/index.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import { Roles } from "./roles/Roles.tsx";
import { nodeLine, tree, type Node } from "./model.ts";
import { useTeam } from "./state.ts";
import "./team.css";

function Results({ node }: { node: Node }) {
  const app = useApp();
  const [results, setResults] = useState<Result[]>();
  const team = useTeam();
  useEffect(() => {
    app.transport.call("team.results", { id: node.id }).then(
      (r) => setResults(r.results),
      () => setResults([]),
    );
  }, [node.id, team]);
  if (!results?.length) return null;
  return (
    <>
      <b>Returned to {node.name}</b>
      {results.map((r) => (
        <div class="team-result" key={r.sessionId}>
          <div class="muted">
            {[r.branch, `${r.commits.length} commits`, `${r.files.length} files`, r.readByParent ? "" : "waiting to be read"].filter(Boolean).join(", ")}
          </div>
          <pre class="output">{r.finalMessage || "No final answer."}</pre>
        </div>
      ))}
    </>
  );
}

export function TeamTab() {
  const app = useApp();
  const { sessions = [], projectId, conn } = useAppState();
  const team = useTeam();
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const [picked, setPicked] = useState<string>();
  const [task, setTask] = useState("");
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string>();
  const why = app.readOnly ? "Not available while read only" : undefined;

  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    app.transport.call("team.roles.list", {}).then(
      (r) => setRoles(r.roles),
      () => setRoles([]),
    );
  }, [conn.status, team]);

  const nodes = projectId ? tree(sessions, team?.helpers ?? [], projectId) : [];
  const roleName = (id: string | undefined) => roles.find((r) => r.id === id)?.name;
  const manager = roles.find((r) => r.maySpawn && r.name === "manager") ?? roles.find((r) => r.maySpawn);
  const chosen = nodes.find((n) => n.id === picked);
  // Results are under the session that started the helper.
  const withResults = chosen ?? nodes[0];

  const start = async () => {
    setStarting(true);
    setError(undefined);
    try {
      const s = await app.transport.call("sessions.start", { projectId: projectId!, roleId: manager!.id, prompt: task, cols: 80, rows: 24 });
      setTask("");
      app.openSession(s.id);
    } catch (e) {
      setError((e as Error).message);
    }
    setStarting(false);
  };

  const arrows = (e: KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const items = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".team-node")];
    const next = items[items.indexOf(e.target as HTMLElement) + (e.key === "ArrowDown" ? 1 : -1)];
    if (next) {
      e.preventDefault();
      next.focus();
    }
  };

  return (
    <div class="page">
      <h2 class="page-title">Team</h2>
      {team?.pending.map((a) => (
        <div class="muted" key={a.id}>
          "{a.parent}" wants to start a helper: {a.task}
        </div>
      ))}
      {nodes.length === 0 && <Placeholder>No helpers yet</Placeholder>}
      <div onKeyDown={arrows}>
        {nodes.map((n) => (
          <div key={n.id} class={n.depth ? "team-branch" : undefined} style={n.depth > 1 ? { marginLeft: `${(n.depth - 1) * 44}px` } : undefined}>
            <button type="button" class="team-node" aria-pressed={n.id === withResults?.id} onClick={() => setPicked(n.id)} onDblClick={() => n.open && app.openSession(n.id)}>
              <b>{n.name}</b>
              <div class="muted">{nodeLine(n, roleName(n.roleId))}</div>
            </button>
          </div>
        ))}
      </div>
      {withResults && (
        <>
          <div class="actions">
            <Button small disabledReason={withResults.open ? undefined : "The session has ended"} onClick={() => app.openSession(withResults.id)}>
              Open session
            </Button>
          </div>
          <Results key={withResults.id} node={withResults} />
        </>
      )}
      <span class="muted">When a helper finishes, its final answer returns to the session that started it.</span>
      <div class="actions">
        <Button disabledReason={why} onClick={() => app.open({ kind: "newSession" })}>
          Spawn a session
        </Button>
      </div>
      {!app.watchOnly && (
        <>
          <b>Start a team</b>
          <TextArea label="Describe the work for the manager to split up." value={task} onInput={setTask} />
          <div class="actions">
            <Button
              variant="primary"
              disabledReason={why ?? (starting ? "Starting..." : !manager ? "No role may spawn" : !task.trim() ? "Describe the work" : undefined)}
              onClick={() => void start()}
            >
              {starting ? "Starting..." : "Start manager session"}
            </Button>
          </div>
          {error && (
            <div class="field-error" role="alert">
              {error}
            </div>
          )}
        </>
      )}
      <Roles />
    </div>
  );
}
