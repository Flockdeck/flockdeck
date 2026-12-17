// The phone's team: who started whom in each project, what each is doing,
// what finished helpers returned, and the way to each helper's branch.
import { useState } from "preact/hooks";
import { StateDot } from "../../app/bits.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { dot } from "../../sessions/model.ts";
import { managerOf, nodeLine, parentOf, sameNodes, teamSummary, tree, withCheckout, worktreeName, type Node } from "../../team/model.ts";
import { useCurrent, useSelect } from "../../app/store.ts";
import { memo } from "../../app/memo.ts";
import type { Dot } from "../../sessions/row.ts";
import { indentOf, startedBy } from "./model.ts";
import { useRoles } from "../../team/roles.ts";
import { useTeam } from "../../team/state.ts";
import { DiscardWork, MessageBox, Results, helperMerge, noHelpersText, teamLandFirst, useWorktrees } from "../../team/TeamTab.tsx";
import { OwnerButton } from "../../app/owner.tsx";
import { end, endHelpers, endLabel } from "../../sessions/actions.ts";
import { plural } from "../../app/text.ts";
import { AnswerAll, AskRow } from "../../team/SpawnAsk.tsx";
import { ProviderBadge } from "../../providers/ProviderBadge.tsx";
import { cost } from "../../usage/model.ts";

/** A node as the list draws it: with its session's dot, cost and provider, and its project. */
type Drawn = Node & { projectId: string; dot: Dot; cost: string; provider?: string | undefined };

/** A node's row, drawn again only when what it shows changes, not for another node's change. */
const TeamRow = memo(function TeamRow(p: { id: string; name: string; depth: number; dot: Dot; provider?: string | undefined; line: string; by?: string | undefined; parent?: string | undefined; picked: boolean; onPick: { current: (id: string) => void } }) {
  return (
    <button type="button" class="phone-row" style={{ paddingLeft: `${indentOf(p.depth)}px` }} aria-expanded={p.picked} onClick={() => p.onPick.current(p.id)}>
      <StateDot state={p.dot} />
      <span class="phone-row-text">
        <b>
          {p.name}
          <ProviderBadge id={p.provider} />
        </b>
        {/* One that needs the person stands out among many. */}
        <span class={p.dot === "waiting" ? "is-waiting" : "muted"}>{p.line}</span>
        {p.by && <span class="muted">{p.by}</span>}
        {/* The indent says it to the eye; a screen reader is told. */}
        {!p.by && p.parent && <span class="sr">started by {p.parent}</span>}
      </span>
    </button>
  );
});

export function Team(p: {
  onOpen: (sessionId: string) => void;
  onBranch: (sessionId: string, worktrees?: string[], worktree?: string) => void;
  /** Opens Review on the branch of a helper whose session ended, which has no branch screen. */
  onReview: (projectId: string, checkout: string) => void;
  onBack: () => void;
  /** Start with roleId chosen. */
  onStartTeam?: (roleId: string) => void;
}) {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  // The window reads the worktrees of the project it is on.
  const worktrees = useWorktrees(projectId);
  const team = useTeam();
  const roles = useRoles([team], app.watchOnly) ?? [];
  const [picked, setPicked] = useState<string>();
  const onPick = useCurrent((id: string) => setPicked(picked === id ? undefined : id));
  const roleName = (id: string | undefined) => roles.find((r) => r.id === id)?.name;
  // Drawn again when a node changes, not for every session's event: most
  // sessions are not in a team.
  const nodes = useSelect(
    app.store,
    (st): Drawn[] => {
      const sessions = st.sessions ?? [];
      return projects.flatMap((x) =>
        tree(sessions, team?.helpers ?? [], x.id, team).map((n) => {
          const s = sessions.find((y) => y.id === n.id);
          return { ...n, projectId: x.id, dot: n.finished && n.state === "exited" ? "finished" : s ? dot(s) : "failed", cost: cost(st.usage?.sessions.find((u) => u.id === n.id)), provider: s?.provider };
        }),
      );
    },
    sameNodes,
  );
  const groups = projects.map((x) => ({ project: x, nodes: nodes.filter((n) => n.projectId === x.id) })).filter((g) => g.nodes.length > 0);
  /** Open session, and the way to a helper's branch to merge it. */
  /** found: the worktree of a helper whose session ended, found by its result's branch, for a host before minor 25. */
  const buttons = (shown: Drawn, found?: string) => {
    const n = withCheckout(shown, found);
    return (
      <>
        <Button disabledReason={n.open ? undefined : "The session has ended"} label={`Open session ${n.name}`} onClick={() => p.onOpen(n.id)}>
          Open session
        </Button>
        {n.open && n.checkout !== "" && n.worktrees.length === 0 && (
          <Button variant="primary" label={`Branch and merge ${n.name}`} onClick={() => p.onBranch(n.id)}>
            Branch and merge
          </Button>
        )}
        {/* A helper whose session ended keeps its worktree: reviewed and merged from Review, or its work discarded. */}
        {!n.open && n.checkout !== "" && n.worktrees.length === 0 && (
          <Button variant="primary" label={`Review branch of ${n.name}`} onClick={() => p.onReview(n.projectId, n.checkout)}>
            Review branch
          </Button>
        )}
        <DiscardWork node={n} />
        {/* In a worktree set each repository's branch merges on its own. */}
        {n.open &&
          n.checkout !== "" &&
          n.worktrees.map((w) => (
            <Button key={w} label={`Branch and merge ${worktreeName(n.checkout, w)} of ${n.name}`} onClick={() => p.onBranch(n.id, n.worktrees, w)}>
              Branch and merge {worktreeName(n.checkout, w)}
            </Button>
          ))}
      </>
    );
  };
  const row = (n: Drawn) => {
    const parent = nodes.find((x) => x.id === parentOf(nodes, n.id))?.name;
    const s = picked === n.id ? app.state.sessions?.find((x) => x.id === n.id) : undefined;
    return (
      <div key={n.id}>
        <TeamRow id={n.id} name={n.name} depth={n.depth} dot={n.dot} provider={n.provider} line={nodeLine(n, roleName(n.roleId), n.cost, n.projectId === projectId ? helperMerge(n, worktrees) : "")} by={startedBy(n.depth, parent)} parent={parent} picked={picked === n.id} onPick={onPick} />
        {picked === n.id && (
          <div class="phone-page">
            <div class="phone-actions">
              {buttons(n)}
              {/* As the desk's session menu has it: the process stops, the conversation stays. */}
              {s && !app.watchOnly && (
                <OwnerButton variant="danger" label={s.state === "exited" ? `Remove ${n.name} from the list` : `End ${n.name}`} onClick={() => end(app, s)}>
                  {endLabel(s)}
                </OwnerButton>
              )}
              {/* At its limit, the helpers whose places can be freed, in one. */}
              {n.places && n.holding.length > 0 && !app.watchOnly && (
                <OwnerButton onClick={() => endHelpers(app, (app.state.sessions ?? []).filter((x) => n.holding.some((h) => h.id === x.id)))}>End {plural(n.holding.length, "finished helper")}</OwnerButton>
              )}
            </div>
            <MessageBox node={n} />
            <Results
              node={n}
              // The window reads the worktrees of the project it is on only.
              worktrees={n.projectId === projectId ? worktrees : undefined}
              actions={(id, checkout) => {
                const helper = nodes.find((x) => x.id === id);
                return helper && buttons(helper, checkout);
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
          {/* With many helpers, what they are doing in a line, as on the desk. */}
          <p class="muted phone-page">{teamSummary(g.nodes)}</p>
          {g.project.id === projectId && teamLandFirst(g.nodes, worktrees) && <p class="muted phone-page">{teamLandFirst(g.nodes, worktrees)}</p>}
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
