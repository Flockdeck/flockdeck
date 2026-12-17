// The team of a project: who started whom, what a
// finished helper answered, the roles, and starting a team.
import { Fragment, type ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Button, Placeholder, Segmented, TextArea, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { Loading, StateDot, useMenu } from "../app/bits.tsx";
import { end, endHelpers, queueAfter, queuePrompt, sessionMenu, whyNoEnd } from "../sessions/actions.ts";
import { cost } from "../usage/model.ts";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { dot, termSize, type Dot } from "../sessions/model.ts";
import { useCurrent, useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { Roles } from "./roles/Roles.tsx";
import { AnswerAll, AskRow } from "./SpawnAsk.tsx";
import { finishedBranches, managerOf, nextFinished, nodeLine, parentOf, projectTeams, stopped, teamRows, withCheckout, teamSummary, worktreeName, type Node, type TeamRow, sameNodes } from "./model.ts";
import { useRoles } from "./roles.ts";
import { useTeam } from "./state.ts";
import { ProviderBadge } from "../providers/ProviderBadge.tsx";
import "./team.css";
import { arrowFocus } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { plural } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";
import { startOrAsk } from "../sessions/memory.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";
import type { WorktreeList } from "../../../proto/ts/proto.ts";
import { branchAt, landFirstText, mergeLine } from "../trees/model.ts";
import { useTreesWith } from "../trees/actions.ts";

/** The worktrees of projectId as the window's forecast last read them, with their merge order; undefined until read. */
export function useWorktrees(projectId: string | undefined): WorktreeList | undefined {
  const app = useApp();
  return useSelect(app.forecast.store, (f) => (f.projectId === projectId ? f.list : undefined));
}

/**
 * Where a helper's branch stands for merging: whether it merges cleanly now,
 * and which branches would then need a rebase. "" for a session in no
 * worktree of its own, in a worktree set, whose repositories merge on their
 * own, or before the worktrees are read.
 */
export const helperMerge = (n: Node, list: WorktreeList | undefined): string =>
  list && n.depth > 0 && n.checkout !== "" && n.worktrees.length === 0 ? mergeLine(list, n.checkout) : "";

/** The worktree a helper's branch is in, from the worktrees read: a helper whose session ended keeps its branch but not its folder. */
export const checkoutOfBranch = (list: WorktreeList | undefined, branch: string): string | undefined => list?.worktrees.find((w) => !w.main && w.branch === branch)?.path;

/** Which branches may merge first, breaking no other, once a helper has finished: "" before. */
export const teamLandFirst = (nodes: readonly Node[], list: WorktreeList | undefined): string =>
  list && finishedBranches(nodes).length > 0 ? landFirstText(list, (p) => branchAt(list, p)) : "";

/**
 * Discard work... (or Remove... once nothing is left in it) for a helper that
 * stopped without an answer: its worktree is kept with its work, as for any
 * worktree, under the same confirmation as Worktrees. Nothing for a worktree
 * set, whose repositories are each removed in Worktrees, or before the
 * worktrees are read.
 */
export function DiscardWork({ node, small }: { node: Node; small?: boolean }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const { list, act } = useTreesWith(app, projectId, app.state.sessions ?? [], (m) => app.say(m));
  const w = stopped(node) && node.worktrees.length === 0 ? list?.worktrees.find((x) => x.path === node.checkout) : undefined;
  if (!w || !act || app.watchOnly) return null;
  const r = act.removal(w);
  return (
    <OwnerButton small={small} variant="danger" label={`${r.label.replace(/\.\.\.$/, "")} of ${node.name}`} disabledReason={r.blocked} onClick={r.run}>
      {r.label}
    </OwnerButton>
  );
}

/**
 * What the helpers of node returned to it, for an Owner. actions gives what
 * goes with each answer, by the helper's session and the worktree its branch
 * is in, when known: the way to its branch. worktrees: those of node's
 * project, which say where each branch stands for merging.
 */
export function Results({ node, actions, worktrees }: { node: Node; actions?: (sessionId: string, checkout: string | undefined) => ComponentChildren; worktrees?: WorktreeList | undefined }) {
  const app = useApp();
  useAppPick("conn");
  const team = useTeam();
  // Only an Owner may read what a helper returned.
  const read = useLoad(() => app.transport.call("team.results", { id: node.id }).then((r) => r.results), [node.id, team], { skip: app.watchOnly });
  const results = read.value;
  if (app.watchOnly) return null;
  // A failed read is not "nothing returned": it says so, with Try again.
  if (!results) return <ReadFailed load={read} title={`Cannot read what was returned to ${node.name}`} />;
  if (!results.length) return null;
  const unread = results.filter((r) => !r.readByParent).length;
  return (
    <>
      <b>Returned to {node.name}</b>
      {read.error && <ReadFailed load={read} />}
      {unread > 0 && <SendNow node={node} unread={unread} />}
      {results.map((r) => {
        const at = r.branch ? checkoutOfBranch(worktrees, r.branch) : undefined;
        return (
          <div class="team-result" key={r.sessionId}>
            <div class="muted">
              {[r.branch, plural(r.commits.length, "commit"), plural(r.files.length, "file"), at && worktrees ? mergeLine(worktrees, at) : "", r.readByParent ? "" : "waiting to be read"].filter(Boolean).join(", ")}
            </div>
            <pre class="output">{r.finalMessage || "No final answer."}</pre>
            {actions && <div class="actions">{actions(r.sessionId, at)}</div>}
          </div>
        );
      })}
    </>
  );
}

/**
 * The finished helpers' branches, reviewed one after another: Next finished
 * opens the review of the next, and says which of them it is.
 */
function NextFinished({ nodes, onPick }: { nodes: readonly Node[]; onPick: (id: string) => void }) {
  const app = useApp();
  const { reviewCheckout } = useAppPick("reviewCheckout");
  const list = finishedBranches(nodes);
  if (list.length === 0) return null;
  const at = list.findIndex((b) => b.checkout === reviewCheckout);
  const next = nextFinished(list, reviewCheckout)!;
  return (
    <div class="actions team-next">
      <span class="muted grow" aria-live="polite">
        {at >= 0 ? `Reviewing ${at + 1} of ${list.length} finished: ${list[at]!.label}` : plural(list.length, "finished branch", "finished branches") + " to review"}
      </span>
      <Button
        small
        hint={`Review ${next.label}`}
        disabledReason={at >= 0 && list.length === 1 ? "It is the only finished branch" : undefined}
        onClick={() => {
          onPick(next.id);
          app.showReview(next.checkout);
        }}
      >
        {at >= 0 ? "Next finished" : "Review finished"}
      </Button>
    </div>
  );
}

/** What a session is asked to send it the answers its helpers left: the host adds them to the turn. */
export const readAnswersPrompt = "Read what your helpers returned, then carry on.";

/**
 * Sends a session the answers waiting for it now, rather than at its next
 * turn: the host types a prompt once it waits at its prompt, and adds the
 * answers to that turn, as it does to every turn.
 */
function SendNow({ node, unread }: { node: Node; unread: number }) {
  const app = useApp();
  const s = useSelect(app.store, (st) => st.sessions?.find((x) => x.id === node.id));
  const action = useAction();
  const why =
    action.busy ? "Sending..."
    : !s || s.state === "exited" ? `${node.name} is not running`
    : s.queued ? `${node.name} has a prompt queued, and gets the answers with it`
    : undefined;
  const send = () =>
    void action.run(async () => {
      if (!s || !(await queuePrompt(app, s, readAnswersPrompt))) return;
      app.say(`${s.name} gets ${unread === 1 ? "the answer" : `the ${unread} answers`} as soon as it waits at its prompt.`);
    });
  return (
    <div class="actions">
      <OwnerButton small disabledReason={why} hint={`Ask ${node.name} to read ${unread === 1 ? "it" : "them"} now, not at its next turn`} onClick={send}>
        Send to {node.name} now
      </OwnerButton>
    </div>
  );
}

/**
 * Writes to a running session from Team, without opening it: the host types
 * the message once the session waits at its prompt, after anything queued.
 * Its reply is in its session, and an answer it returns comes back here.
 */
export function MessageBox({ node }: { node: Node }) {
  const app = useApp();
  const s = useSelect(app.store, (st) => st.sessions?.find((x) => x.id === node.id));
  const [text, setText] = useState("");
  const sending = useAction();
  if (app.watchOnly || !s || s.state === "exited") return null;
  const send = () =>
    void sending.run(async () => {
      app.say(await queueAfter(app, s, text.trim()));
      setText("");
    });
  return (
    <div class="team-message">
      <TextArea label={`Message to ${node.name}`} value={text} onInput={setText} hint="Typed into its session as soon as it waits at its prompt. Its reply is in its session." />
      <div class="actions">
        <OwnerButton small disabledReason={sending.busy ? "Sending..." : !text.trim() ? "Type a message" : undefined} onClick={send}>
          Send
        </OwnerButton>
      </div>
      {sending.error && <ErrorText>{sending.error}</ErrorText>}
    </div>
  );
}

/**
 * Open session, and the way to review and merge a helper's work. named puts
 * the session's name in each button's spoken name, for a result's buttons.
 * checkout: the worktree of a helper whose session ended, found by its
 * result's branch, for a host before minor 25.
 */
function NodeButtons({ node: shown, named, checkout }: { node: Node; named?: boolean; checkout?: string | undefined }) {
  const node = withCheckout(shown, checkout);
  const app = useApp();
  const s = useSelect(app.store, (st) => st.sessions?.find((x) => x.id === node.id));
  const of = (text: string) => (named ? `${text} of ${node.name}` : undefined);
  return (
    <>
      <Button small label={of("Open session")} disabledReason={node.open ? undefined : "The session has ended"} onClick={() => app.openSession(node.id)}>
        Open session
      </Button>
      {/* A helper runs, holding one of its lead's places, until it is ended, answered or not. */}
      {node.depth > 0 && s && s.state !== "exited" && !app.watchOnly && (
        <OwnerButton
          small
          variant={node.finished ? undefined : "danger"}
          label={`End ${node.name}`}
          hint={node.finished ? "It has answered: ending it frees its place for another helper. Its branch stays." : "Stops it before it answers. Its branch stays."}
          disabledReason={whyNoEnd(s)}
          onClick={() => end(app, s)}
        >
          End session...
        </OwnerButton>
      )}
      {/* At its limit, the helpers whose places can be freed, in one. */}
      {node.places && node.holding.length > 0 && !app.watchOnly && (
        <OwnerButton
          small
          label={of(`End ${plural(node.holding.length, "finished helper")}`)}
          onClick={() => endHelpers(app, (app.state.sessions ?? []).filter((x) => node.holding.some((h) => h.id === x.id)))}
        >
          End {plural(node.holding.length, "finished helper")}
        </OwnerButton>
      )}
      {/* A helper in a worktree of its own: its branch is its work, to review and merge. In a
          worktree set each repository's branch is reviewed and merged on its own. */}
      {node.checkout !== "" && node.worktrees.length === 0 && (
        <Button small label={of("Review branch")} onClick={() => app.showReview(node.checkout)}>
          Review branch
        </Button>
      )}
      <DiscardWork node={node} small />
      {node.checkout !== "" &&
        node.worktrees.map((w) => (
          <Button small key={w} label={of(`Review ${worktreeName(node.checkout, w)}`)} onClick={() => app.showReview(w)}>
            Review {worktreeName(node.checkout, w)}
          </Button>
        ))}
    </>
  );
}

/**
 * A team node's menu, with its session's: end it, rename it, find in its
 * terminal. A helper whose session has ended has none. The menu is drawn by
 * the Team view, from menu.node.
 */
function useNodeMenu(): ((e: MouseEvent, id: string) => void) & { node: ComponentChildren } {
  const app = useApp();
  // The command box offers the menu of the node last opened.
  const last = useRef<string | undefined>(undefined);
  const menu = useMenu();
  menu.offer(() => {
    const s = app.state.sessions?.find((x) => x.id === last.current);
    return s && { what: s.name, items: sessionMenu(app, s) };
  });
  const open = (e: MouseEvent, id: string) => {
    last.current = id;
    const s = app.state.sessions?.find((x) => x.id === id);
    if (s) menu.open(e, sessionMenu(app, s));
  };
  return Object.assign(open, { node: menu.node });
}

/** A node of the team as drawn, with the dot of its session, what it has cost and the provider it runs on. */
type DrawnNode = Node & { dot: Dot; cost: string; provider: string | undefined };


/** The team of one open project, as drawn. */
type ProjectTeam = { id: string; name: string; nodes: DrawnNode[] };

const sameTeams = (a: readonly ProjectTeam[], b: readonly ProjectTeam[]) => a.length === b.length && a.every((t, i) => t.id === b[i]!.id && t.name === b[i]!.name && sameNodes(t.nodes, b[i]!.nodes));

/**
 * The roles of the open project, and the team of each open project that has
 * one, nodes the open project's. Drawn again when a node changes, not for
 * every session's event: most sessions are not in a team.
 */
function useNodes() {
  const app = useApp();
  const { projectId } = useAppPick("projectId", "conn");
  const team = useTeam();
  const read = useRoles([team], app.watchOnly);
  // Until the roles are read, none is known to start helpers, nor known not to.
  const roles = read ?? [];
  const teams = useSelect(
    app.store,
    (st): ProjectTeam[] => {
      const sessions = st.sessions ?? [];
      return projectTeams(sessions, team?.helpers ?? [], st.projects ?? [], team).map((t) => ({
        id: t.project.id,
        name: t.project.name,
        nodes: t.nodes.map((n) => {
          const s = sessions.find((x) => x.id === n.id);
          return { ...n, dot: n.finished && n.state === "exited" ? "finished" : s ? dot(s) : "failed", cost: cost(st.usage?.sessions.find((u) => u.id === n.id)), provider: s?.provider };
        }),
      }));
    },
    sameTeams,
  );
  const nodes = teams.find((t) => t.id === projectId)?.nodes ?? [];
  const roleName = (id: string | undefined) => roles.find((r) => r.id === id)?.name;
  // The tree is drawn from the sessions: until they are read, no helper is known to be missing.
  const sessionsRead = useSelect(app.store, (st) => st.sessions !== undefined);
  return { team, roles, rolesRead: read !== undefined, sessionsRead, nodes, teams, roleName, projectId };
}

/** The sessions whose ended helpers are shown, not folded, what opens or folds them, and what opens them. */
function useOpenFolds(): [ReadonlySet<string>, (parent: string) => void, (parent: string) => void] {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  return [
    open,
    (parent) => {
      const next = new Set(open);
      if (!next.delete(parent)) next.add(parent);
      setOpen(next);
    },
    (parent) => setOpen((was) => (was.has(parent) ? was : new Set([...was, parent]))),
  ];
}

/** The row that folds a session's ended helpers, or shows them. */
function FoldRow(p: { fold: Extract<TeamRow, { fold: unknown }>["fold"]; class: string; style: Record<string, string>; onToggle: (parent: string) => void }) {
  const { count, open } = p.fold;
  return (
    <button type="button" class={p.class} data-key={`fold-${p.fold.parent}`} aria-expanded={open} style={p.style} onClick={() => p.onToggle(p.fold.parent)}>
      <span class="muted">{open ? `Fold ${count} ended helpers` : `${count} ended helpers`}</span>
    </button>
  );
}

/** What a line of the Team tool window does when clicked or opened for its menu. */
interface LineHandlers {
  open(node: Pick<Node, "id" | "open">, projectId: string): void;
  menu(e: MouseEvent, id: string): void;
}

/**
 * A line of the Team tool window: its dot and its name. Its props are what it
 * shows, so a node whose tool changes, which every working helper does at
 * each step, draws no line, and one whose state changes draws its own.
 */
const TeamLine = memo(function TeamLine(p: { id: string; projectId: string; dot: Dot; label: string; depth: number; open: boolean; on: { current: LineHandlers } }) {
  return (
    <button
      type="button"
      class="row team-line"
      data-key={p.id}
      style={{ paddingLeft: `${10 + 16 * p.depth}px` }}
      // An ended helper has no session to open: Team shows what it returned.
      title={p.open ? undefined : "Show it in Team"}
      onClick={() => p.on.current.open(p, p.projectId)}
      onContextMenu={(e) => p.on.current.menu(e, p.id)}
    >
      <StateDot state={p.dot} />
      <span class="ellipsis">{p.label}</span>
    </button>
  );
});

const noManagerText = 'No role can start helpers. Edit a role under Roles and tick "Can start helpers".';

/**
 * The Team tool window. Arrows move in it. Once another open project has a
 * team too, it shows every project's team at once, each under its name.
 */
export function TeamTool() {
  const app = useApp();
  useAppPick("conn");
  const nodeMenu = useNodeMenu();
  const { nodes, teams, roleName, sessionsRead, projectId } = useNodes();
  const [open, toggle] = useOpenFolds();
  const [every, setEvery] = useState(false);
  const others = teams.some((t) => t.id !== projectId);
  const all = every && others;
  const shown: ProjectTeam[] = all ? teams : [{ id: projectId ?? "", name: "", nodes }];
  const summary = teamSummary(nodes);
  const lines = useRef<HTMLDivElement>(null);
  useRoving(lines, ".team-line");
  const on = useCurrent<LineHandlers>({
    // A session opens in its own project; an ended helper is shown in its project's Team.
    open: (node, project) => (node.open ? app.openSession(node.id) : app.switchProject(project, () => app.showTeamNode(node.id))),
    menu: nodeMenu,
  });
  const arrows = (e: KeyboardEvent) => {
    const items = (e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".team-line");
    if (arrowFocus(e.key, items, e.target)) e.preventDefault();
  };
  return (
    <>
      <ToolHeader title="Team" />
      {nodeMenu.node}
      {others && (
        <div class="tool-bar tool-bar-start">
          <Segmented
            label="Show"
            value={all ? "all" : "this"}
            onChange={(v) => setEvery(v === "all")}
            options={[
              { value: "this", label: "This project" },
              { value: "all", label: `All projects ${teams.length}` },
            ]}
          />
        </div>
      )}
      <div class="tool-body" ref={lines} onKeyDown={arrows}>
        {!all && nodes.length === 0 && <NoHelpers read={sessionsRead} />}
        {/* A row opens its session; the helpers' answers and branches are in the Team tab. */}
        {!all && summary && (
          <div class="session-line">
            <p class="muted team-summary ellipsis">{summary}</p>
            <span class="grow" />
            <Button small variant="link" onClick={() => app.open({ kind: "team" })}>
              Show in Team
            </Button>
          </div>
        )}
        {shown.map((t) => (
          <Fragment key={t.id}>
            {all && (
              <div class="session-line team-project">
                <h3 class="group-head ellipsis">{t.name}</h3>
                <span class="muted ellipsis">{teamSummary(t.nodes)}</span>
                <span class="grow" />
                {t.id !== projectId && (
                  <Button small variant="link" label={`Switch to ${t.name}`} onClick={() => app.switchProject(t.id)}>
                    Switch to
                  </Button>
                )}
              </div>
            )}
            {teamRows(t.nodes, open).map((r) =>
              "fold" in r ? (
                <FoldRow key={`fold-${r.fold.parent}`} fold={r.fold} class="row team-line" style={{ paddingLeft: `${10 + 16 * r.fold.depth}px` }} onToggle={toggle} />
              ) : (
                <TeamLine
                  key={r.node.id}
                  id={r.node.id}
                  projectId={t.id}
                  dot={r.node.dot}
                  label={[r.node.name, roleName(r.node.roleId)].filter(Boolean).join(" · ")}
                  depth={r.node.depth}
                  open={r.node.open}
                  on={on}
                />
              ),
            )}
          </Fragment>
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

/** What Team says before any helper has started. */
export const noHelpersText = "No helpers yet. A helper is another Claude session, started by a manager (a session whose role can start helpers), that works on part of a task on its own branch and reports back. Start a team to begin.";

/** Team with no helper drawn: none yet, once the sessions it is drawn from are read, and until then, loading. */
const NoHelpers = (p: { read: boolean }) => (p.read ? <Placeholder>{noHelpersText}</Placeholder> : <Loading text="Loading the team..." />);

export function TeamTab() {
  const app = useApp();
  useAppPick("conn");
  const { team, roles, rolesRead, sessionsRead, nodes, roleName, projectId } = useNodes();
  const worktrees = useWorktrees(projectId);
  const first = teamLandFirst(nodes, worktrees);
  const [picked, setPicked] = useState<string>();
  const [open, toggle, unfold] = useOpenFolds();
  const summary = teamSummary(nodes);
  const [task, setTask] = useState("");
  // What was typed for a new session before Start a team instead, taken once.
  const carried = useSelect(app.store, (s) => s.teamTask);
  useEffect(() => {
    if (carried === undefined) return;
    setTask(carried);
    app.store.set({ teamTask: undefined });
  }, [carried]);
  // A helper picked in the Team tool window, taken once.
  const asked = useSelect(app.store, (s) => s.teamPick);
  useEffect(() => {
    if (asked === undefined || nodes.length === 0) return;
    setPicked(asked);
    // An ended helper may be folded under the session that started it.
    const parent = parentOf(nodes, asked);
    if (parent) unfold(parent);
    app.store.set({ teamPick: undefined });
  }, [asked, nodes.length]);
  const starting = useAction();
  const why = app.whyReadOnly;
  const nodeMenu = useNodeMenu();

  const manager = managerOf(roles);
  const chosen = nodes.find((n) => n.id === picked);
  // Results are under the session that started the helper.
  const withResults = chosen ?? nodes[0];

  const start = () =>
    void starting.run(async () => {
      await startOrAsk(app, async (startAnyway) => {
        const s = await app.transport.call("sessions.start", { projectId: projectId!, roleId: manager!.id, prompt: task, startAnyway, ...termSize });
        setTask("");
        app.openSession(s.id);
      });
    });

  const graph = useRef<HTMLDivElement>(null);
  useRoving(graph, ".team-node");
  const arrows = (e: KeyboardEvent) => {
    const items = (e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>(".team-node");
    if (arrowFocus(e.key, items, e.target)) e.preventDefault();
  };

  return (
    <div class="team">
      {nodeMenu.node}
      <div class="page team-graph">
        {(team?.pending.length ?? 0) > 1 && (
          <div class="actions">
            <AnswerAll asks={team!.pending} />
          </div>
        )}
        {team?.pending.map((a) => <AskRow key={a.id} ask={a} />)}
        {nodes.length === 0 && <NoHelpers read={sessionsRead} />}
        {summary && <p class="muted team-summary">{summary}</p>}
        {first && <p class="muted team-summary">{first}</p>}
        <NextFinished nodes={nodes} onPick={setPicked} />
        <div ref={graph} onKeyDown={arrows}>
          {teamRows(nodes, open).map((r) => {
            const depth = "fold" in r ? r.fold.depth : r.node.depth;
            const place = { class: depth ? "team-branch" : undefined, style: depth > 1 ? { marginLeft: `${(depth - 1) * 44}px` } : undefined };
            if ("fold" in r)
              return (
                <div key={`fold-${r.fold.parent}`} {...place}>
                  <FoldRow fold={r.fold} class="team-node team-fold" style={{}} onToggle={toggle} />
                </div>
              );
            const n = r.node;
            return (
              <div key={n.id} {...place}>
                <button
                  type="button"
                  class={n.dot === "waiting" ? "team-node team-needs" : "team-node"}
                  data-key={n.id}
                  aria-pressed={n.id === withResults?.id}
                  onClick={() => setPicked(n.id)}
                  onDblClick={() => n.open && app.openSession(n.id)}
                  onContextMenu={(e) => nodeMenu(e, n.id)}
                >
                  <StateDot state={n.dot} />
                  <span>
                    <b>
                      {n.name}
                      <ProviderBadge id={n.provider} />
                    </b>
                    <span class={n.dot === "waiting" ? "list-line is-waiting" : "list-line"}>{nodeLine(n, roleName(n.roleId), n.cost, helperMerge(n, worktrees))}</span>
                  </span>
                </button>
              </div>
            );
          })}
        </div>
        {withResults && (
          <>
            <div class="actions">
              <NodeButtons node={withResults} />
            </div>
            <MessageBox key={`message-${withResults.id}`} node={withResults} />
            <Results
              key={withResults.id}
              node={withResults}
              worktrees={worktrees}
              actions={(id, checkout) => {
                const helper = nodes.find((n) => n.id === id);
                return helper && <NodeButtons node={helper} named checkout={checkout} />;
              }}
            />
          </>
        )}
        <span class="muted">When a helper finishes, its final answer returns to the session that started it.</span>
      </div>
      <div class="page team-side">
        <Roles />
        {!app.watchOnly && (
          <div class="team-start">
            <b>Start a team</b>
            <TextArea
              label="Describe the work for the manager to split up"
              value={task}
              onInput={setTask}
              hint={`The manager works in ${app.project?.name ?? "the project folder"} itself, and starts helpers on branches of their own, each with your approval.`}
            />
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
