// A session tab (the real CLI, with a header above it) and Session info.
import { useEffect, useRef, useState } from "preact/hooks";
import type { EarlierConversation, Session } from "../../../proto/ts/proto.ts";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading, useMenu } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import { tabId } from "../app/layout.ts";
import { TerminalView } from "../term/TerminalView.tsx";
import { attachToSession, end, rename, restart, resume, sessionMenu } from "./actions.ts";
import { checkoutName, imageTypes, processLine, stateLine } from "./model.ts";
import { useStats } from "./stats.ts";
import { headLine } from "../usage/model.ts";

function useSession(id: string): Session | undefined | null {
  const { sessions } = useAppState();
  return sessions ? (sessions.find((s) => s.id === id) ?? null) : undefined;
}

export function SessionTab({ sessionId }: { sessionId: string }) {
  const app = useApp();
  const s = useSession(sessionId);
  const menu = useMenu();
  const usage = headLine(useAppState().usage?.sessions.find((x) => x.id === sessionId));
  const picker = useRef<HTMLInputElement>(null);
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  // Relative to the session's own checkout; one outside it is absolute and not linked.
  const file = s.filesTouched?.findLast((f) => !/^([\/]|[A-Za-z]:)/.test(f));
  const checkout = s.checkout === app.project?.root ? "" : s.checkout;
  return (
    <div class="session-tab">
      <div class="session-head">
        <div class="session-line">
          <b class="ellipsis">{s.name}</b>
          <span class={"session-state " + (s.state === "waiting" ? "is-waiting" : "muted")}>{stateLine(s)}</span>
          <span class="grow" />
          {usage && <span class="muted session-usage">{usage}</span>}
          <Button small variant="link" onClick={() => app.open({ kind: "sessionInfo", sessionId })}>
            Session info
          </Button>
          <button type="button" class="btn btn-link btn-small" aria-haspopup="menu" onClick={(e) => menu.open(e, sessionMenu(app, s))}>
            Session menu
          </button>
        </div>
        <div class="session-line">
          <span class="muted">{checkoutName(s)}</span>
          {file && (
            <Button small variant="link" onClick={() => app.open({ kind: "file", path: file, checkout })}>
              {file}
            </Button>
          )}
          <span class="grow" />
          <Button
            small
            variant="link"
            disabledReason={app.readOnly ? "Not available while read only" : s.state === "exited" ? "The session has exited" : undefined}
            onClick={() => picker.current?.click()}
          >
            Attach image
          </Button>
          <input
            ref={picker}
            type="file"
            hidden
            accept={imageTypes.join(",")}
            onChange={(e) => {
              const f = e.currentTarget.files?.[0];
              if (f) void attachToSession(app, s, f);
              e.currentTarget.value = "";
            }}
          />
        </div>
      </div>
      {s.termId ? (
        <TerminalView key={s.termId} id={s.termId} kind="claude" />
      ) : (
        // A session kept across a host restart has no process until restarted.
        <div class="centre">
          <span class="muted">This session is not running. The conversation is saved.</span>
          <Button variant="primary" disabledReason={app.readOnly ? "Not available while read only" : undefined} onClick={() => restart(app, s)}>
            Restart (resumes)
          </Button>
        </div>
      )}
      {s.state === "exited" && (
        <Banner tone="error" title="Claude exited">
          <span>The conversation is saved. The running turn is lost.</span>
          <Button small disabledReason={app.readOnly ? "Not available while read only" : undefined} onClick={() => restart(app, s)}>
            Resume
          </Button>
          <Button small onClick={() => app.close(tabId({ kind: "session", sessionId }))}>
            Close tab
          </Button>
        </Banner>
      )}
      {menu.node}
    </div>
  );
}

export function SessionInfo({ sessionId }: { sessionId: string }) {
  const app = useApp();
  const s = useSession(sessionId);
  const stats = useStats();
  const { projects = [], conn } = useAppState();
  const [earlier, setEarlier] = useState<EarlierConversation[]>([]);
  useEffect(() => {
    if (!s || app.readOnly) return;
    void app.attempt(async () => setEarlier((await app.transport.call("sessions.listEarlier", { projectId: s.projectId })).conversations));
  }, [s?.projectId, conn.status]);
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  const usage = stats?.find((x) => x.id === sessionId);
  const why = app.readOnly ? "Not available while read only" : undefined;
  const rows: [string, string][] = [
    ["State", stateLine(s)],
    ["Background work", s.background > 0 ? String(s.background) : "none"],
    ["Process", usage ? processLine(usage) : "not running"],
    ["Session id", s.id],
    ["Model, mode", `${s.model || "Claude's own"}, ${s.permissionMode || "your setting"} (start flags; change inside with /model)`],
    ["Started", `by ${s.startedBy}`],
    ["Folder", s.checkout],
  ];
  return (
    <div class="page">
      <h2 class="page-title">{s.name}</h2>
      <dl class="facts facts-ruled">
        {rows.map(([k, v]) => (
          <>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </>
        ))}
      </dl>
      <div class="actions">
        <Button disabledReason={why} onClick={() => rename(app, s)}>
          Rename
        </Button>
        <Button disabledReason={why} onClick={() => restart(app, s)}>
          Restart (resumes)
        </Button>
        <Button variant="danger" disabledReason={why ?? (s.state === "exited" ? "The session has exited" : undefined)} onClick={() => end(app, s)}>
          End session
        </Button>
      </div>
      <p class="muted">
        Closing a tab keeps the process. Ending stops it; --resume brings the conversation back, not a running turn. Esc and answers typed in the
        terminal send no hook, so status can lag.
      </p>
      <h3 class="page-title">Earlier conversations</h3>
      {earlier.length === 0 ? (
        <Placeholder>No earlier conversations.</Placeholder>
      ) : (
        <table class="table">
          <thead>
            <tr>
              <th>Conversation</th>
              <th>Project</th>
              <th>When</th>
              <th>
                <span class="sr">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {earlier.map((c) => (
              <tr key={c.conversationId}>
                <td>{c.title}</td>
                <td>{projects.find((p) => p.id === s.projectId)?.name}</td>
                <td>{new Date(c.updatedAt).toLocaleDateString([], { day: "numeric", month: "short" })}</td>
                <td>
                  <Button small disabledReason={why} onClick={() => void resume(app, s.projectId, c.conversationId)}>
                    Resume
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
