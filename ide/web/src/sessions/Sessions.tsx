// The session list, earlier conversations, and who
// needs you. Nothing here answers Claude.
import { useEffect, useRef, useState } from "preact/hooks";
import type { EarlierConversation, Project, Session } from "../../../proto/ts/proto.ts";
import { searching, useSearch, type Search } from "./search.ts";
import { Button, ErrorText, Input, Placeholder, Segmented } from "../controls/index.ts";
import { visible } from "../app/text.ts";
import { Loading, StateDot, ToolHeader, useMenu } from "../app/bits.tsx";
import { useApp, useAppPick, useKeys } from "../app/ctx.ts";
import { exportTranscript, resume, sessionMenu } from "./actions.ts";
import { ago, checkoutName, dot, needsLine, otherFolders, sessionGroups, stateLine, waiting } from "./model.ts";
import { day } from "../app/time.ts";
import { arrowFocus } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { useCurrent, useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { clashText, sessionClashes } from "../trees/forecast.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";

interface RowHandlers {
  open(id: string): void;
  menu(e: Event, s: Session): void;
}

/** A session's row. Drawn again only when its own props or its forecast change, not for another session's event. */
const SessionRow = memo(function SessionRow(p: { session: Session; parent?: string; offline: boolean; selected?: boolean; on: { current: RowHandlers } }) {
  const app = useApp();
  const s = p.session;
  const clashes = useSelect(app.forecast.store, (f) => {
    const found = sessionClashes(f, s);
    return found.length ? clashText(found) : "";
  });
  return (
    <button
      type="button"
      class={"row list-row session-row" + (p.selected ? " is-selected" : "")}
      data-key={s.id}
      aria-current={p.selected ? "true" : undefined}
      onClick={() => p.on.current.open(s.id)}
      onContextMenu={(e) => p.on.current.menu(e, s)}
      onKeyDown={(e) => {
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
        e.preventDefault();
        arrowFocus(e.key, (e.currentTarget.closest(".tool-body") ?? document).querySelectorAll<HTMLElement>(".session-row"), e.currentTarget);
      }}
    >
      <StateDot state={dot(s)} />
      <span class="list-title">
        {s.name}
        {s.pinned && <span class="muted"> (pinned)</span>}
      </span>
      <span class="list-line">{checkoutName(s)}</span>
      <span class={s.state === "waiting" ? "list-line is-waiting" : s.state === "exited" ? "list-line is-bad" : "list-line"}>
        {stateLine(s)}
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
    </div>
  );
  if (searching(query)) return <>{field}<Found projectId={projectId!} found={found} open={open} /></>;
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

/** The conversations a search found, each with what matched; one a session holds opens it. */
function Found(p: { projectId: string; found: Search; open: (conversationId: string, fork: boolean) => Promise<void> }) {
  const app = useApp();
  const { result, error } = p.found;
  if (error) return <ErrorText>{error}</ErrorText>;
  if (!result) return <Loading text="Searching conversations..." />;
  if (result.matches.length === 0) return <Placeholder>No conversation says that.</Placeholder>;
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

export function SessionsTool() {
  const keys = useKeys();
  const app = useApp();
  const { sessions, projects: listed, conn } = useAppPick("sessions", "projects", "conn", "projectId", "layout");
  const projects = listed ?? [];
  const [view, setView] = useState<"open" | "earlier">("open");
  const menu = useMenu();
  const current = app.activeTab();
  const currentId = current?.kind === "session" ? current.sessionId : undefined;
  const groups = sessionGroups(sessions ?? [], projects);
  const others = otherFolders(sessions ?? [], listed);
  const closed = useClosedProjects(others.length > 0);
  const list = useRef<HTMLDivElement>(null);
  useRoving(list, ".session-row");
  const on = useCurrent<RowHandlers>({ open: (id) => app.openSession(id), menu: (e, s) => menu.open(e, sessionMenu(app, s)) });
  const names = new Map((sessions ?? []).map((s) => [s.id, s.name]));
  const offline = conn.status !== "connected";
  const row = (s: Session) => (
    <SessionRow key={s.id} session={s} parent={s.parentId ? names.get(s.parentId) : undefined} offline={offline} selected={s.id === currentId} on={on} />
  );
  return (
    <>
      <ToolHeader title="Sessions">
        <Button small variant="link" onClick={() => app.nextWaiting(1)}>
          Next waiting {keys("waitingNext")}
        </Button>
      </ToolHeader>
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
      <div class="tool-body" ref={list}>
        {view === "earlier" ? (
          <Earlier />
        ) : !sessions ? (
          <Loading text="Loading sessions..." />
        ) : groups.length + others.length === 0 ? (
          <Placeholder>No sessions</Placeholder>
        ) : (
          <>
            {groups.map((g) => (
              <div key={g.p.id}>
                <h3 class="group-head">{g.p.name}</h3>
                {g.list.map(row)}
              </div>
            ))}
            {others.length > 0 && (
              <div>
                <h3 class="group-head">Other folders</h3>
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
                          disabledReason={closed && !known ? "Open its folder with Open folder..." : undefined}
                          busyLabel={!app.readOnly && !closed ? "Reading..." : undefined}
                          onClick={() => known && void app.reopenProject(known)}
                        >
                          Reopen folder
                        </OwnerButton>
                      </div>
                      {g.list.map(row)}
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

export function NeedsYou() {
  const keys = useKeys();
  const app = useApp();
  const { sessions = [], conn } = useAppPick("sessions", "conn");
  const [, tick] = useState(0);
  useEffect(() => {
    const t = setInterval(() => tick((n) => n + 1), 10_000);
    return () => clearInterval(t);
  }, []);
  const list = waiting(sessions);
  const lastSeen = conn.status === "disconnected" ? conn.lastSeen : undefined;
  return (
    <>
      <ToolHeader title="Needs you" />
      <div class="tool-body">
        {lastSeen && <Placeholder>Last seen {lastSeen.toLocaleTimeString()}</Placeholder>}
        {list.length === 0 ? (
          <div class="empty">
            <b>Nothing needs you</b>
            <p class="muted">Sessions waiting for you appear here.</p>
          </div>
        ) : (
          list.map((s, i) => (
            <div class={i === 0 ? "card card-waiting" : "card"} key={s.id}>
              <b>{s.name}</b>
              <div class="needs-line">
                {needsLine(s)}, {ago(s.stateSince, lastSeen?.getTime())} ago
              </div>
              <Button small label={`Open ${s.name}`} onClick={() => app.openSession(s.id)}>
                Open
              </Button>
            </div>
          ))
        )}
        <p class="needs-note muted">
          {keys("waitingNext")} next, {keys("waitingPrev")} previous.
        </p>
      </div>
    </>
  );
}
