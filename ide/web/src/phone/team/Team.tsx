// The phone's team: who started whom in each project, what each is doing,
// what finished helpers returned, and the way to each helper's branch.
import { useState } from "preact/hooks";
import { StateDot } from "../../app/bits.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { dot } from "../../sessions/model.ts";
import { managerOf, nodeLine, parentOf, placesText, tree, worktreeName, type Node } from "../../team/model.ts";
import { indentOf, startedBy } from "./model.ts";
import { useRoles, useTeam } from "../../team/state.ts";
import { MessageBox, Results, noHelpersText } from "../../team/TeamTab.tsx";
import { OwnerButton } from "../../app/owner.tsx";
import { end, endHelpers, whyNoEnd } from "../../sessions/actions.ts";
import { plural } from "../../app/text.ts";
import { AnswerAll, AskRow } from "../../team/SpawnAsk.tsx";
import { ProviderBadge } from "../../providers/ProviderBadge.tsx";
import { cost } from "../../usage/model.ts";

export function Team(p: {
  onOpen: (sessionId: string) => void;
  onBranch: (sessionId: string, worktrees?: string[], worktree?: string) => void;
  onBack: () => void;
  /** Start with roleId chosen. */
  onStartTeam?: (roleId: string) => void;
}) {
  const app = useApp();
  const { sessions = [], projects = [], usage } = useAppPick("sessions", "projects", "conn", "usage");
  const team = useTeam();
  const roles = useRoles([team], app.watchOnly) ?? [];
  const [picked, setPicked] = useState<string>();
  const roleName = (id: string | undefined) => roles.find((r) => r.id === id)?.name;
  const groups = projects.map((x) => ({ project: x, nodes: tree(sessions, team?.helpers ?? [], x.id) })).filter((g) => g.nodes.length > 0);
  const nodes = groups.flatMap((g) => g.nodes);
  /** Open session, and the way to a helper's branch to merge it. */
  const buttons = (n: Node) => (
    <>
      <Button disabledReason={n.open ? undefined : "The session has ended"} label={`Open session ${n.name}`} onClick={() => p.onOpen(n.id)}>
        Open session
      </Button>
      {n.open && n.checkout !== "" && n.worktrees.length === 0 && (
        <Button variant="primary" label={`Branch and merge ${n.name}`} onClick={() => p.onBranch(n.id)}>
          Branch and merge
        </Button>
      )}
      {/* In a worktree set each repository's branch merges on its own. */}
      {n.open &&
        n.checkout !== "" &&
        n.worktrees.map((w) => (
          <Button key={w} onClick={() => p.onBranch(n.id, n.worktrees, w)}>
            Branch and merge {worktreeName(n.checkout, w)}
          </Button>
        ))}
    </>
  );
  const row = (n: Node) => {
    const s = sessions.find((x) => x.id === n.id);
    const parent = nodes.find((x) => x.id === parentOf(nodes, n.id))?.name;
    const by = startedBy(n.depth, parent);
    return (
      <div key={n.id}>
        <button type="button" class="phone-row" style={{ paddingLeft: `${indentOf(n.depth)}px` }} aria-expanded={picked === n.id} onClick={() => setPicked(picked === n.id ? undefined : n.id)}>
          <StateDot state={n.finished && n.state === "exited" ? "finished" : s ? dot(s) : "failed"} />
          <span class="phone-row-text">
            <b>
              {n.name}
              <ProviderBadge id={s?.provider} />
            </b>
            <span class="muted">{nodeLine(n, roleName(n.roleId), cost(usage?.sessions.find((u) => u.id === n.id)))}</span>
            {by && <span class="muted">{by}</span>}
            {/* The indent says it to the eye; a screen reader is told. */}
            {!by && parent && <span class="sr">started by {parent}</span>}
          </span>
        </button>
        {picked === n.id && (
          <div class="phone-page">
            <div class="phone-actions">
              {buttons(n)}
              {/* As the desk's session menu has it: the process stops, the conversation stays. */}
              {s && !app.watchOnly && (
                <OwnerButton variant="danger" label={`End ${n.name}`} disabledReason={whyNoEnd(s)} onClick={() => end(app, s)}>
                  End session...
                </OwnerButton>
              )}
              {/* At its limit, the helpers whose places can be freed, in one. */}
              {placesText(n) && n.holding.length > 0 && !app.watchOnly && (
                <OwnerButton onClick={() => endHelpers(app, sessions.filter((x) => n.holding.some((h) => h.id === x.id)))}>End {plural(n.holding.length, "finished helper")}</OwnerButton>
              )}
            </div>
            <MessageBox node={n} />
            <Results
              node={n}
              actions={(id) => {
                const helper = nodes.find((x) => x.id === id);
                return helper && buttons(helper);
              }}
            />
          </div>
        )}
      </div>
    );
  };
  return (
    <>
      {(team?.pending.length ?? 0) > 1 && (
        <div class="phone-page phone-actions">
          <AnswerAll asks={team!.pending} />
        </div>
      )}
      {team?.pending.map((a) => <AskRow key={a.id} ask={a} class="phone-page" />)}
      {groups.length === 0 && <p class="muted phone-page">{noHelpersText}</p>}
      {groups.length === 0 && !app.watchOnly && p.onStartTeam && (
        <div class="phone-page">
          <OwnerButton
            variant="primary"
            disabledReason={managerOf(roles) ? undefined : "No role can start helpers. Roles are made in Team on the desk."}
            onClick={() => p.onStartTeam!(managerOf(roles)!.id)}
          >
            Start a team
          </OwnerButton>
        </div>
      )}
      {groups.map((g) => (
        <section key={g.project.id} aria-label={g.project.name}>
          <h2 class="phone-heading">{g.project.name}</h2>
          {g.nodes.map(row)}
        </section>
      ))}
      <p class="muted phone-page">When a helper finishes, its final answer returns to the session that started it.</p>
      {/* At the bottom, where the thumb is; the header's Back is at the top. */}
      <div class="phone-page">
        <Button onClick={p.onBack}>Back to sessions</Button>
      </div>
    </>
  );
}
