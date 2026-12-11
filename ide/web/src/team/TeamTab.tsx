// The team of a project: who started whom, what a
// finished helper answered, the roles, and starting a team.
import { useRef, useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { Button, Placeholder, TextArea, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { StateDot, ToolHeader } from "../app/bits.tsx";
import { dot, termSize } from "../sessions/model.ts";
import { Roles } from "./roles/Roles.tsx";
import { nodeLine, tree, type Node } from "./model.ts";
import { useRoles, useTeam } from "./state.ts";
import "./team.css";
import { arrowFocus } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { plural } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";

// The role a team starts with, if the project has one of this name.
const managerRole = "manager";

function Results({ node }: { node: Node }) {
  const app = useApp();
  useAppPick("conn");
  const team = useTeam();
  // Only an Owner may read what a helper returned.
  const results = useLoad(
    () => app.transport.call("team.results", { id: node.id }).then((r) => r.results, () => []),
    [node.id, team],
    { skip: app.watchOnly },
  ).value;
  if (app.watchOnly || !results?.length) return null;
  return (
    <>
      <b>Returned to {node.name}</b>
      {results.map((r) => (
        <div class="team-result" key={r.sessionId}>
          <div class="muted">
            {[r.branch, plural(r.commits.length, "commit"), plural(r.files.length, "file"), r.readByParent ? "" : "waiting to be read"].filter(Boolean).join(", ")}
          </div>
          <pre class="output">{r.finalMessage || "No final answer."}</pre>
        </div>
      ))}
    </>
  );
}

/** The roles of a project and the nodes of its team. */
function useNodes() {
  const app = useApp();
  const { sessions = [], projectId } = useAppPick("sessions", "projectId", "conn");
  const team = useTeam();
  const read = useRoles([team], app.watchOnly);
  // Until the roles are read, none is known to start helpers, nor known not to.
  const roles = read ?? [];
  const nodes = projectId ? tree(sessions, team?.helpers ?? [], projectId) : [];
  const roleName = (id: string | undefined) => roles.find((r) => r.id === id)?.name;
  return { team, roles, rolesRead: read !== undefined, nodes, roleName, projectId, sessions };
}

/** The dot of a node, in the shapes the session list uses. */
function NodeDot({ node, sessions }: { node: Node; sessions: Session[] }) {
  const s = sessions.find((x) => x.id === node.id);
  return <StateDot state={node.finished && node.state === "exited" ? "finished" : s ? dot(s) : "failed"} />;
}

const noManagerText = 'No role can start helpers. Edit a role under Roles and tick "Can start helpers".';

/** The Team tool window. Arrows move in it. */
export function TeamTool() {
  const app = useApp();
  useAppPick("conn");
  const { nodes, roleName, sessions } = useNodes();
  const lines = useRef<HTMLDivElement>(null);
  useRoving(lines, ".team-line");
  const arrows = (e: KeyboardEvent) => {
    const items = (e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".team-line");
    if (arrowFocus(e.key, items, e.target)) e.preventDefault();
  };
  return (
    <>
      <ToolHeader title="Team" />
      <div class="tool-body" ref={lines} onKeyDown={arrows}>
        {nodes.length === 0 && <Placeholder>No helpers yet</Placeholder>}
        {nodes.map((n) => (
          <button
            key={n.id}
            type="button"
            class="row team-line"
            data-key={n.id}
            style={{ paddingLeft: `${10 + 16 * n.depth}px` }}
            disabled={!n.open}
            onClick={() => app.openSession(n.id)}
          >
            <NodeDot node={n} sessions={sessions} />
            <span class="ellipsis">{[n.name, roleName(n.roleId)].filter(Boolean).join(" · ")}</span>
          </button>
        ))}
      </div>
      <div class="tool-foot tool-foot-ruled">
        <OwnerButton variant="primary" onClick={() => app.open({ kind: "newSession" })}>
          New session
        </OwnerButton>
        {!app.watchOnly && (
          <Button
            onClick={() => {
              app.open({ kind: "team" });
              requestAnimationFrame(() => document.querySelector<HTMLElement>(".team-start textarea")?.focus());
            }}
          >
            Start a team
          </Button>
        )}
      </div>
    </>
  );
}

export function TeamTab() {
  const app = useApp();
  useAppPick("conn");
  const { team, roles, rolesRead, nodes, roleName, projectId, sessions } = useNodes();
  const [picked, setPicked] = useState<string>();
  const [task, setTask] = useState("");
  const starting = useAction();
  const why = app.whyReadOnly;

  const manager = roles.find((r) => r.maySpawn && r.name === managerRole) ?? roles.find((r) => r.maySpawn);
  const chosen = nodes.find((n) => n.id === picked);
  // Results are under the session that started the helper.
  const withResults = chosen ?? nodes[0];

  const start = () =>
    void starting.run(async () => {
      const s = await app.transport.call("sessions.start", { projectId: projectId!, roleId: manager!.id, prompt: task, ...termSize });
      setTask("");
      app.openSession(s.id);
    });

  const graph = useRef<HTMLDivElement>(null);
  useRoving(graph, ".team-node");
  const arrows = (e: KeyboardEvent) => {
    const items = (e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".team-node");
    if (arrowFocus(e.key, items, e.target)) e.preventDefault();
  };

  return (
    <div class="team">
      <div class="page team-graph">
        {team?.pending.map((a) => (
          <div class="muted" key={a.id}>
            "{a.parent}" wants to start a helper: {a.task}
          </div>
        ))}
        {nodes.length === 0 && <Placeholder>No helpers yet</Placeholder>}
        <div ref={graph} onKeyDown={arrows}>
          {nodes.map((n) => (
            <div key={n.id} class={n.depth ? "team-branch" : undefined} style={n.depth > 1 ? { marginLeft: `${(n.depth - 1) * 44}px` } : undefined}>
              <button type="button" class="team-node" data-key={n.id} aria-pressed={n.id === withResults?.id} onClick={() => setPicked(n.id)} onDblClick={() => n.open && app.openSession(n.id)}>
                <NodeDot node={n} sessions={sessions} />
                <span>
                  <b>{n.name}</b>
                  <span class="list-line">{nodeLine(n, roleName(n.roleId))}</span>
                </span>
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
      </div>
      <div class="page team-side">
        <Roles />
        {!app.watchOnly && (
          <div class="team-start">
            <b>Start a team</b>
            <TextArea label="Describe the work for the manager to split up" value={task} onInput={setTask} />
            <div class="actions">
              <OwnerButton
                variant="primary"
                disabledReason={starting.busy ? "Starting..." : !rolesRead ? "Reading roles..." : !manager ? noManagerText : !task.trim() ? "Describe the work" : undefined}
                onClick={start}
              >
                {starting.busy ? "Starting..." : "Start manager session"}
              </OwnerButton>
            </div>
            {/* What to change is named, not only that nothing can start. */}
            {rolesRead && !manager && !why && <span class="muted">{noManagerText}</span>}
            {starting.error && <ErrorText>{starting.error}</ErrorText>}
          </div>
        )}
      </div>
    </div>
  );
}
