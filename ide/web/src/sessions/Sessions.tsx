// The session list, earlier conversations, and who
// needs you. Nothing here answers Claude.
import { maxIndent } from "../team/indent.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import type { ComponentProps } from "preact";
import type { EarlierConversation, Project, Session } from "../../../proto/ts/proto.ts";
import { searching, useSearch, type Search } from "./search.ts";
import { Announce, Button, Empty, ErrorText, Input, Placeholder, Segmented } from "../controls/index.ts";
import { visible } from "../app/text.ts";
import { Loading, StateDot, useMenu } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useKeys } from "../app/keyLabels.ts";
import { endFinished, exportTranscript, readConversation, resume, sessionMenu } from "./actions.ts";
import { MoveBackNotice } from "../limits/MoveBackNotice.tsx";
import { ago, checkoutName, dot, endable, filterFrom, filterOf, listKey, mayBeStuck, needsLine, otherFolders, sessionsById, sessionGroups, sessionMatches, shownText, stateCounts, stateGroupNames, stateGroups, stateLine, waitedEvery, waiting, waitingCount, withHelpers, type Grouping, type StateFilter } from "./model.ts";
import { parseJSON, type Storage } from "../app/storage.ts";
import { plural } from "../app/text.ts";
import { day } from "../app/time.ts";
import { arrowFocus } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { useCurrent, useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { clashText, sessionClashes } from "../trees/clashes.ts";
import { OwnerButton } from "../app/owner.tsx";
import { lazy } from "../app/lazy.tsx";
import { ownerOnly } from "../devices/model.ts";
import { useNow } from "../app/now.ts";
import { keepGrouping, readGrouping } from "./grouping.ts";
import { ProviderBadge } from "../providers/ProviderBadge.tsx";
import type { Picked } from "./pick.ts";

interface RowHandlers {
  click(e: MouseEvent, id: string): void;
  pick(id: string, how: { run?: boolean; add?: boolean; from?: string }): void;
  menu(e: Event, s: Session): void;
}

/** A session's row. Drawn again only when its own props or its forecast change, not for another session's event. */
const SessionRow = memo(function SessionRow(p: { session: Session; parent?: string; depth?: number; where?: string; offline: boolean; selected?: boolean; picked?: boolean; on: { current: RowHandlers } }) {
  const app = useApp();
  const s = p.session;
  const clashes = useSelect(app.forecast.store, (f) => {
    const found = sessionClashes(f, s);
    return found.length ? clashText(found) : "";
  });
  return (
    <button
      type="button"
      class={"row list-row session-row" + (p.selected ? " is-selected" : "") + (p.picked ? " is-picked" : "")}
      data-key={s.id}
      data-menu-key={s.id}
      aria-current={p.selected ? "true" : undefined}
      // A helper sits a step in under the session that started it, a few steps at most; its line names that session.
      style={p.depth ? { paddingLeft: `calc(var(--s-10) + ${Math.min(p.depth, maxIndent) * 16}px)` } : undefined}
      onClick={(e) => p.on.current.click(e, s.id)}
      onContextMenu={(e) => p.on.current.menu(e, s)}
      // Space picks the row, as in a file list; Enter opens it.
      onKeyUp={(e) => e.key === " " && e.preventDefault()}
      onKeyDown={(e) => {
        if (e.key === " ") {
          e.preventDefault();
          return p.on.current.pick(s.id, { add: true });
        }
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
        e.preventDefault();
        const next = arrowFocus(e.key, (e.currentTarget.closest(".tool-body") ?? document).querySelectorAll<HTMLElement>(".session-row"), e.currentTarget);
        if (next && e.shiftKey) p.on.current.pick(next.dataset.key!, { run: true, from: s.id });
      }}
    >
      <StateDot state={dot(s)} />
      <span class="list-title">
        {s.name}
        <ProviderBadge id={s.provider} />
        {s.pinned && <span class="muted"> (pinned)</span>}
        {p.picked && <span class="sr">, selected</span>}
      </span>
      <span class="list-line">{whereLine(p.where, checkoutName(s))}</span>
      <span class={s.state === "waiting" || mayBeStuck(s) ? "list-line is-waiting" : s.state === "exited" && !s.resuming ? "list-line is-bad" : "list-line"}>
        {stateLine(s)}
        {s.state === "waiting" && <Waited since={s.stateSince} />}
        {p.parent ? `, started by ${p.parent}` : ""}
        {p.offline ? " (last seen)" : ""}
      </span>
      {s.notice && <span class="list-line">{s.notice}</span>}
      {/* Quiet, and part of the row's name for a screen reader; a click opens
          the Worktrees page, as the row's menu does from the keyboard. */}
      {clashes && (
        <span
          class="list-line forecast-mark"
          title={`${clashes} Opens Worktrees.`}
          onClick={(e) => {
            e.stopPropagation();
            app.open({ kind: "trees" });
          }}
        >
          {clashes}
        </span>
      )}
    </button>
  );
});

/** How long a session has waited, on the clock all rows share, so a row is drawn again only as its own time moves. */
function Waited(p: { since: string }) {
  const now = useNow(true, waitedEvery);
  return <>, {ago(p.since, now)} ago</>;
}

/** Where a session works: its folder, after its project's name when the list does not group by project. */
export const whereLine = (project: string | undefined, folder: string) => (project && project !== folder ? `${project}, ${folder}` : folder);

function Earlier() {
  const app = useApp();
  const { projectId, conn } = useAppPick("projectId", "conn");
  const [list, setList] = useState<EarlierConversation[]>();
  // Read again after Resume or Fork: the host leaves out a conversation that
  // is open, and one offered again would be resumed twice.
  const [reads, setReads] = useState(0);
  const open = async (conversationId: string, fork: boolean) => {
    await resume(app, projectId!, conversationId, fork);
    setReads((n) => n + 1);
  };
  // Another project's list is not shown while this one's is read.
  useEffect(() => setList(undefined), [projectId]);
  useEffect(() => {
    if (!projectId || conn.status !== "connected" || app.readOnly) return;
    let current = true;
    void app.attempt(async () => {
      const { conversations } = await app.transport.call("sessions.listEarlier", { projectId });
      if (current) setList(conversations);
    });
    return () => {
      current = false;
    };
  }, [projectId, conn.status, reads]);
  const [query, setQuery] = useState("");
  const found = useSearch(projectId, query, reads);
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  const field = (
    <div class="earlier-search">
      <Input label="Search conversations" query value={query} onInput={setQuery} />
      {/* Here before the results, so what a search found is read out. */}
      <Announce text={searching(query) ? foundText(found) : ""} />
    </div>
  );
  if (searching(query)) return <>{field}<Found projectId={projectId!} query={query.trim()} found={found} open={open} clear={() => setQuery("")} /></>;
  if (!list) return <>{field}<Loading text="Loading earlier conversations..." /></>;
  if (list.length === 0) return <>{field}<Placeholder>No earlier conversations.</Placeholder></>;
  return (
    <>
      {field}
      {list.map((c) => (
        <div class="earlier" key={c.conversationId}>
          <div class="grow">
            <div class="list-title">{c.title}</div>
            <div class="list-line">{day(new Date(c.updatedAt))}</div>
          </div>
          <OwnerButton small variant="link" label={`Read ${visible(c.title)}`} onClick={() => readConversation(app, projectId!, c)}>
            Read
          </OwnerButton>
          <OwnerButton small label={`Resume ${visible(c.title)}`} onClick={() => void open(c.conversationId, false)}>
            Resume
          </OwnerButton>
          {/* A new session on a copy: the conversation itself is left as it was. */}
          <OwnerButton small variant="link" label={`Fork ${visible(c.title)}`} onClick={() => void open(c.conversationId, true)}>
            Fork
          </OwnerButton>
          <OwnerButton small variant="link" label={`Export ${visible(c.title)}`} onClick={() => void exportTranscript(app, projectId!, c.conversationId)}>
            Export
          </OwnerButton>
        </div>
      ))}
    </>
  );
}

/** What a conversation search found, as read out; "" while it searches. */
export const foundText = ({ result, error }: Search): string =>
  error ? error : !result ? "" : result.matches.length === 0 ? "No conversation says that." : `${plural(result.matches.length, "conversation")} found.`;

/** The conversations a search found, each with what matched; one a session holds opens it. */
function Found(p: { projectId: string; query: string; found: Search; open: (conversationId: string, fork: boolean) => Promise<void>; clear: () => void }) {
  const app = useApp();
  const { result, error } = p.found;
  if (error) return <ErrorText>{error}</ErrorText>;
  if (!result) return <Loading text="Searching conversations..." />;
  if (result.matches.length === 0) return <Placeholder action={{ label: "Clear search", run: p.clear }}>No conversation says that.</Placeholder>;
  return (
    <>
      {result.matches.map((c) => (
        <div class="earlier" key={c.conversationId}>
          <div class="grow">
            <div class="list-title">{visible(c.title)}</div>
            <div class="list-line">{day(new Date(c.updatedAt))}</div>
            {c.snippets.map((s, i) => (
              <div class="list-line earlier-snippet" key={i}>
                {visible(s)}
              </div>
            ))}
          </div>
          <OwnerButton small variant="link" label={`Read ${visible(c.title)}`} onClick={() => readConversation(app, p.projectId, c, p.query)}>
            Read
          </OwnerButton>
          {c.sessionId ? (
            <Button small label={`Open ${visible(c.title)}`} onClick={() => app.openSession(c.sessionId!)}>
              Open
            </Button>
          ) : (
            <>
              <OwnerButton small label={`Resume ${visible(c.title)}`} onClick={() => void p.open(c.conversationId, false)}>
                Resume
              </OwnerButton>
              <OwnerButton small variant="link" label={`Fork ${visible(c.title)}`} onClick={() => void p.open(c.conversationId, true)}>
                Fork
              </OwnerButton>
            </>
          )}
          <OwnerButton small variant="link" label={`Export ${visible(c.title)}`} onClick={() => void exportTranscript(app, p.projectId, c.conversationId)}>
            Export
          </OwnerButton>
        </div>
      ))}
      {result.more && <p class="muted earlier-more">The 50 newest matches are shown. Add words to narrow the search.</p>}
    </>
  );
}

/**
 * The projects the host has closed and remembers, read while there are
 * sessions of a project that is not open. Only an owner can read them.
 */
function useClosedProjects(wanted: boolean): Project[] | undefined {
  const app = useApp();
  const { projects, conn } = useAppPick("projects", "conn");
  const [closed, setClosed] = useState<Project[]>();
  useEffect(() => {
    if (!wanted || app.readOnly) return;
    let current = true;
    app.transport.call("projects.closed", {}).then(
      (r) => current && setClosed(r.projects),
      () => current && setClosed([]),
    );
    return () => {
      current = false;
    };
  }, [wanted, projects, conn.status]);
  return closed;
}

/** What the list shows: a state, or the working sessions that may be stuck, which the desk alone tells apart. */
type ShowFilter = StateFilter | "stuck";
const filterLabels: Record<ShowFilter, string> = { all: "All", waiting: "Waiting", stuck: "May be stuck", working: "Working", finished: "Finished" };


const foldedKey = "flockdeck.sessionsFolded";
/** How the list groups its sessions, kept in this window. */
function useGrouping(storage: Storage): [Grouping, (g: Grouping) => void] {
  const [grouping, setGrouping] = useState<Grouping>(() => readGrouping(storage));
  const set = (g: Grouping) => {
    setGrouping(g);
    keepGrouping(storage, g);
  };
  return [grouping, set];
}

/** The projects whose sessions the list shows folded, kept in this window. */
function useFolded(storage: Storage): [ReadonlySet<string>, (id: string) => void, (ids: readonly string[], fold: boolean) => void] {
  const [folded, setFolded] = useState<ReadonlySet<string>>(() => {
    const kept = parseJSON(storage.getItem(foldedKey));
    return new Set(Array.isArray(kept) ? kept.filter((x): x is string => typeof x === "string") : []);
  });
  const keep = (next: Set<string>) => {
    setFolded(next);
    storage.setItem(foldedKey, JSON.stringify([...next]));
  };
  const toggle = (id: string) => {
    const next = new Set(folded);
    if (!next.delete(id)) next.add(id);
    keep(next);
  };
  const setAll = (ids: readonly string[], fold: boolean) => {
    const next = new Set(folded);
    for (const id of ids) fold ? next.add(id) : next.delete(id);
    keep(next);
  };
  return [folded, toggle, setAll];
}

/** A project's heading, which folds its sessions: its name, how many it has, and how many wait. */
function GroupHead(p: { id: string; name: string; list: readonly Session[]; folded: boolean; onToggle: (id: string) => void; byState: boolean }) {
  // A state's heading is its state already.
  const waits = p.byState ? 0 : p.list.filter((s) => s.state === "waiting").length;
  const stuck = p.byState ? 0 : p.list.filter(mayBeStuck).length;
  const count = [waits && `${waits} waiting`, stuck && `${stuck} may be stuck`, p.list.length].filter(Boolean).join(", ");
  return (
    <h3 class="group-head session-group-head">
      <button type="button" class="session-fold" aria-expanded={!p.folded} onClick={() => p.onToggle(p.id)}>
        <span aria-hidden="true">
          {p.folded ? "▸" : "▾"}
        </span>
        <span class="grow ellipsis">{p.name}</span>
        <span class={waits || stuck ? "session-group-count is-waiting" : "session-group-count muted"}>{count}</span>
      </button>
    </h3>
  );
}

type RowProps = ComponentProps<typeof SessionRow>;

/** A row that follows its session as it changes, while the list around it is not drawn again. */
const LiveSessionRow = memo(function LiveSessionRow(p: RowProps) {
  const app = useApp();
  const session = useSelect(app.store, (st) => sessionsById(st.sessions).get(p.session.id) ?? p.session, Object.is);
  return <SessionRow {...p} session={session} />;
});

export function SessionsTool() {
  const keys = useKeys();
  const app = useApp();
  const { projects: listed, conn } = useAppPick("projects", "conn", "projectId", "layout");
  const [query, setQuery] = useState("");
  // The list is drawn again only when what it shows around its rows changes;
  // each row follows its own session.
  const { sessions } = useSelect(
    app.store,
    (st) => ({ sessions: st.sessions, key: listKey(st.sessions, query.trim() !== "") }),
    (a, b) => a.key === b.key,
  );
  const projects = listed ?? [];
  const [view, setView] = useState<"open" | "earlier">("open");
  const [filter, setFilter] = useState<ShowFilter>("all");
  const [folded, toggleFold, foldAll] = useFolded(app.storage);
  const [grouping, setGrouping] = useGrouping(app.storage);
  // The command box offers the menu of the session in hand.
  const menu = useMenu();
  menu.offer(() => {
    const s = app.state.sessions?.find((x) => x.id === menu.inHand());
    return s && { what: s.name, items: sessionMenu(app, s) };
  });
  const current = app.activeTab();
  const currentId = current?.kind === "session" ? current.sessionId : undefined;
  const all = sessions ?? [];
  // The filter and search narrow every group; a group they empty is left out.
  const narrowing = filter !== "all" || query.trim() !== "";
  const projectName = (s: Session) => projects.find((p) => p.id === s.projectId)?.name;
  const shown = (s: Session) => (filter === "all" || (filter === "stuck" ? mayBeStuck(s) : filterOf(s) === filter)) && sessionMatches(s, query, projectName(s));
  // Each group is a heading that folds: a project's id, or a state's.
  const grouped =
    grouping === "state"
      ? stateGroups(all, projects).map((g) => ({ id: `state:${g.state}`, name: stateGroupNames[g.state], list: g.list }))
      : sessionGroups(all, projects).map((g) => ({ id: g.p.id, name: g.p.name, list: g.list }));
  const groups = grouped.map((g) => ({ ...g, list: g.list.filter(shown) })).filter((g) => g.list.length > 0);
  const allFolded = groups.length > 0 && groups.every((g) => folded.has(g.id));
  const others = otherFolders(all, listed)
    .map((g) => ({ ...g, list: g.list.filter(shown) }))
    .filter((g) => g.list.length > 0);
  const counts = { ...stateCounts(all), stuck: all.filter(mayBeStuck).length };
  const waitingNow = waitingCount(all);
  const finished = endable([...groups.flatMap((g) => g.list), ...others.flatMap((g) => g.list)]);
  const closed = useClosedProjects(others.length > 0);
  const list = useRef<HTMLDivElement>(null);
  useRoving(list, ".session-row");
  // Several picked, for the actions of PickedBar; a plain click opens one and lets them go.
  const [picks, setPicks] = useState<Picked>(none);
  // The rules load with PickedBar, at the first pick.
  const choose: RowHandlers["pick"] = (id, how) => void loadBar().then((m) => setPicks((was) => m.pickIn(list.current!, was, id, how)));
  const on = useCurrent<RowHandlers>({
    click: (e, id) => (e.ctrlKey || e.metaKey || e.shiftKey ? choose(id, { run: e.shiftKey, add: e.ctrlKey || e.metaKey }) : (setPicks(none), app.openSession(id))),
    pick: choose,
    menu: (e, s) => menu.open(e, sessionMenu(app, s)),
  });
  const names = new Map((sessions ?? []).map((s) => [s.id, s.name]));
  const offline = conn.status !== "connected";
  // Grouped by state, a row names its project when more than one is open.
  const where = (s: Session) => (grouping === "state" && projects.length > 1 ? projectName(s) : undefined);
  const row = ({ s, depth }: { s: Session; depth: number }) => (
    <LiveSessionRow key={s.id} session={s} parent={s.parentId ? names.get(s.parentId) : undefined} depth={depth} where={where(s)} offline={offline} selected={s.id === currentId} picked={picks.ids.includes(s.id)} on={on} />
  );
  const rows = (list: readonly Session[]) => withHelpers(list).map(row);
  return (
    <>
      <ToolHeader title="Sessions">
        <Button small variant="link" disabledReason={waitingNow ? undefined : "No session is waiting"} shortcut={keys("waitingNext")} onClick={() => app.nextWaiting(1)}>
          Next waiting {waitingNow}
        </Button>
      </ToolHeader>
      <MoveBackNotice sessions={sessions ?? []} />
      <div class="tool-bar tool-bar-start">
        <Segmented
          label="Which sessions"
          value={view}
          onChange={setView}
          options={[
            { value: "open", label: `Open ${sessions?.length ?? ""}`.trim() },
            { value: "earlier", label: "Earlier" },
          ]}
        />
      </div>
      {view === "open" && (all.length >= filterFrom || narrowing || grouping === "state") && (
        <div class="tool-bar session-filter">
          <Segmented
            label="Show"
            value={filter}
            onChange={setFilter}
            // May be stuck is offered while any session may be.
            options={(["all", "waiting", "stuck", "working", "finished"] as const).filter((f) => f !== "stuck" || counts.stuck > 0 || filter === "stuck").map((f) => ({ value: f, label: `${filterLabels[f]} ${counts[f]}` }))}
          />
          <Segmented
            label="Group by"
            value={grouping}
            onChange={setGrouping}
            options={[
              { value: "project", label: "Project" },
              { value: "state", label: "State" },
            ]}
          />
          <div class="session-filter-row">
            <Input label="Filter sessions" query value={query} onInput={setQuery} />
            <Announce text={narrowing && sessions ? shownText(groups.reduce((n, g) => n + g.list.length, 0) + others.reduce((n, g) => n + g.list.length, 0)) : ""} />
            {groups.length > 1 && (
              <Button small variant="link" onClick={() => foldAll(groups.map((g) => g.id), !allFolded)}>
                {allFolded ? "Unfold all" : "Fold all"}
              </Button>
            )}
            {finished.length > 0 && (
              <OwnerButton small variant="link" label={`End ${plural(finished.length, "finished session")}...`} onClick={() => endFinished(app, finished)}>
                End finished...
              </OwnerButton>
            )}
          </div>
        </div>
      )}
      {picks.ids.length > 0 && <PickedBar ids={picks.ids} set={setPicks} />}
      <div class="tool-body" ref={list} onFocusIn={menu.hold}>
        {view === "earlier" ? (
          <Earlier />
        ) : !sessions ? (
          <Loading text="Loading sessions..." />
        ) : groups.length + others.length === 0 ? (
          narrowing ? (
            <Placeholder action={{ label: "Show all sessions", run: () => (setFilter("all"), setQuery("")) }}>No sessions match.</Placeholder>
          ) : (
            <Empty title="No sessions yet">A session is Claude Code working in a project. Start one with New session, and it is listed here with its state.</Empty>
          )
        ) : (
          <>
            {groups.map((g) => (
              <div key={g.id}>
                <GroupHead id={g.id} name={g.name} list={g.list} folded={folded.has(g.id)} onToggle={toggleFold} byState={grouping === "state"} />
                {!folded.has(g.id) && rows(g.list)}
              </div>
            ))}
            {others.length > 0 && (
              <div>
                <h3 class="group-head">Other projects</h3>
                <p class="muted session-other-note">Still running from projects that were closed.</p>
                {others.map((g) => {
                  const known = closed?.find((p) => p.id === g.projectId);
                  return (
                    <div key={g.projectId}>
                      <div class="session-other-head">
                        <span class="list-line grow">{known?.name ?? checkoutName(g.list[0]!)}</span>
                        <OwnerButton
                          small
                          variant="link"
                          disabledReason={closed && !known ? "Open it again from Projects" : undefined}
                          busyLabel={!app.readOnly && !closed ? "Reading..." : undefined}
                          onClick={() => known && void app.reopenProject(known)}
                        >
                          Reopen project
                        </OwnerButton>
                      </div>
                      {rows(g.list)}
                    </div>
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
      <div class="tool-foot tool-foot-ruled">
        <OwnerButton
          variant="primary"
          disabledReason={!app.project ? "No project is open" : undefined}
          onClick={() => app.open({ kind: "newSession" })}
        >
          New session
        </OwnerButton>
      </div>
      {menu.node}
    </>
  );
}

// The phone's card for a request, loaded the first time Needs you has a prompt to answer.
const none: Picked = { ids: [] };
// One loader for the bar and the rules of picking, which it holds.
const loadBar = () => import("./PickedBar.tsx");
const PickedBar = lazy(() => loadBar().then((m) => m.PickedBar));
const RequestCard = lazy(() => import("../phone/cards/Cards.tsx").then((m) => m.RequestCard));

export function NeedsYou() {
  const keys = useKeys();
  const app = useApp();
  const { conn, requests, projects = [] } = useAppPick("conn", "requests", "projects");
  const list = useSelect(app.store, (st) => waiting(st.sessions ?? []));
  const now = useNow(list.length > 0, waitedEvery);
  const lastSeen = conn.status === "disconnected" ? conn.lastSeen : undefined;
  return (
    <>
      <ToolHeader title="Needs you" />
      <div class="tool-body">
        {lastSeen && <Placeholder>Last seen {lastSeen.toLocaleTimeString()}</Placeholder>}
        {list.length === 0 ? (
          <Empty title="Nothing needs you">Sessions waiting for you appear here.</Empty>
        ) : (
          list.map((s, i) => {
            // A permission prompt is answered here, as on the phone; a Watch device only opens the session.
            const ask = app.watchOnly ? undefined : requests.find((r) => r.sessionId === s.id && r.outcome === "open" && r.kind === "permission");
            return (
              <div class={i === 0 ? "card card-waiting" : "card"} key={s.id}>
                <b>{s.name}</b>
                <div class="needs-line muted">{whereLine(projects.find((p) => p.id === s.projectId)?.name, checkoutName(s))}</div>
                <div class="needs-line">
                  {needsLine(s)}, {ago(s.stateSince, lastSeen?.getTime() ?? now)} ago
                </div>
                {ask && (
                  <div class="cards needs-ask">
                    <RequestCard moved={false} first request={ask} session={s} position={undefined} />
                  </div>
                )}
                <Button small label={`Open ${s.name}`} onClick={() => app.openSession(s.id)}>
                  Open
                </Button>
              </div>
            );
          })
        )}
        <p class="needs-note muted">
          {keys("waitingNext")} next, {keys("waitingPrev")} previous.
        </p>
      </div>
    </>
  );
}
