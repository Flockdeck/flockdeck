// A session tab (the real CLI, with a header above it) and Session info.
import { Fragment } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import type { EarlierConversation, Session } from "../../../proto/ts/proto.ts";
import { Announce, Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading, useMenu } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { tabId } from "../app/layout.ts";
import { useSelect } from "../app/store.ts";
import { TerminalView } from "../term/TerminalView.tsx";
import { ProviderBadge } from "../providers/ProviderBadge.tsx";
import { providerName } from "../providers/model.ts";
import { useProviders } from "../providers/state.ts";
import { end, exportTranscript, readConversation, rename, restart, resume, sendEscape, sessionMenu, whyNoAttach, endLabel, whyNoInterrupt } from "./actions.ts";
import { checkoutName, editedFiles, imageTypes, processLine, resumingText, heardState, stateLine } from "./model.ts";
import { useSessionAttach } from "./images.ts";
import { plural, visible } from "../app/text.ts";
import { useStats } from "./stats.ts";
import { headLine, modelLine } from "../usage/model.ts";
import { day } from "../app/time.ts";
import { OwnerButton } from "../app/owner.tsx";
import { HelpersLine, LimitNotice, MovingNotice, StuckNotice } from "./lateNotices.ts";
import { quietOnActivity } from "./quiet.ts";
import { lazy } from "../app/lazy.tsx";

// The desktop's other lines over a session, loaded as lateNotices.ts loads its.
const FinishedLine = quietOnActivity(lazy(() => import("./Helpers.tsx").then((m) => m.FinishedLine), ""));
const QueuedLine = quietOnActivity(lazy(() => import("./Queue.tsx").then((m) => m.QueuedLine), ""));
const QueueForm = lazy(() => import("./QueueForm.tsx").then((m) => m.QueueForm), "");

/** The session, drawn again only when it changes: another session's change leaves this tab as it is. */
export function useSession(id: string): Session | undefined | null {
  return useSelect(useApp().store, (st) => (st.sessions ? (st.sessions.find((s) => s.id === id) ?? null) : undefined), Object.is);
}

export function SessionTab({ sessionId }: { sessionId: string }) {
  const app = useApp();
  const s = useSession(sessionId);
  const menu = useMenu();
  const usage = useSelect(app.store, (st) => headLine(st.usage?.sessions.find((x) => x.id === sessionId)), Object.is);
  const picker = useRef<HTMLInputElement>(null);
  const queueing = useAppPick("queueing").queueing === sessionId;
  const setQueueing = (on: boolean) => app.store.set({ queueing: on ? sessionId : undefined });
  const image = useSessionAttach();
  const said = useSaidOnChange(s ? heardState(s) : "");
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  // Relative to the session's own checkout; one outside it is absolute and not linked.
  const edited = editedFiles(s).inside;
  const file = edited[0];
  const checkout = s.checkout === app.project?.root ? "" : s.checkout;
  return (
    <div class="session-tab">
      <div class="session-head">
        <div class="session-line">
          <b class="ellipsis">{s.name}</b>
          <ProviderBadge id={s.provider} />
          <span class={"session-state " + (s.state === "waiting" || s.state === "limited" ? "is-waiting" : "muted")}>{stateLine(s)}</span>
          {/* Said as the state changes, so that a session that starts waiting is heard, and not at each tool it runs. */}
          <Announce text={said} />
          <span class="grow" />
          {usage && <span class="muted session-usage">{usage}</span>}
          <button type="button" class="btn btn-link btn-small" aria-haspopup="menu" aria-expanded={menu.isOpen} onClick={(e) => menu.open(e, sessionMenu(app, s))}>
            Session menu
          </button>
        </div>
        {s.notice && (
          <div class="session-line">
            <span class="muted">{s.notice}</span>
          </div>
        )}
        <div class="session-line">
          <span class="muted ellipsis">{checkoutName(s)}</span>
          {file && (
            <Button small variant="link" onClick={() => app.open({ kind: "file", path: file, checkout })}>
              {visible(file)}
            </Button>
          )}
          {edited.length > 1 && (
            <Button small variant="link" onClick={() => app.open({ kind: "branchSummary", sessionId })}>
              {plural(edited.length, "file")} edited
            </Button>
          )}
          <span class="grow" />
          <OwnerButton small variant="link" hint="Typed into the session once Claude waits at its prompt" onClick={() => setQueueing(!queueing)}>
            Queue prompt
          </OwnerButton>
          <OwnerButton small variant="link" hint="Sends Esc to Claude, which stops its turn" disabledReason={whyNoInterrupt(s)} onClick={() => void sendEscape(app, s)}>
            Interrupt
          </OwnerButton>
          <OwnerButton
            small
            variant="link"
            disabledReason={whyNoAttach(s)}
            busyLabel={image.attaching ? "Uploading..." : undefined}
            onClick={() => picker.current?.click()}
          >
            Attach image
          </OwnerButton>
          <input
            ref={picker}
            type="file"
            hidden
            accept={imageTypes.join(",")}
            onChange={(e) => {
              const f = e.currentTarget.files?.[0];
              if (f) image.attach(s, f);
              e.currentTarget.value = "";
            }}
          />
        </div>
        <LimitNotice session={s} />
        <MovingNotice session={s} />
        <StuckNotice session={s} />
        <HelpersLine session={s} />
        <FinishedLine session={s} />
        {queueing && <QueueForm session={s} onDone={() => setQueueing(false)} />}
        <QueuedLine session={s} />
      </div>
      {s.termId ? (
        <TerminalView key={s.termId} id={s.termId} kind="claude" name={visible(s.name)} />
      ) : (
        // A session kept across a host restart has no process until the host
        // starts it again, or, when it does not, until resumed.
        <div class="centre">
          <span class="muted">{s.resuming ? resumingText : "This session is not running. The conversation is saved."}</span>
          {!s.resuming && (
            <OwnerButton variant="primary" onClick={() => restart(app, s)}>
              Resume
            </OwnerButton>
          )}
        </div>
      )}
      {/* With no terminal, the place of the terminal already offers Resume. One the host starts again needs nothing. */}
      {s.state === "exited" && s.termId && !s.resuming && (
        <Banner
          tone="error"
          title="Claude exited"
          actions={
            <>
              <OwnerButton small onClick={() => restart(app, s)}>
                Resume
              </OwnerButton>
              <Button small onClick={() => app.close(tabId({ kind: "session", sessionId }))}>
                Close tab
              </Button>
            </>
          }
        >
          <span>The conversation is saved. The running turn is lost.</span>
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
  const { projects = [], conn, usage: reported } = useAppPick("projects", "conn", "usage");
  const providers = useProviders();
  const [earlier, setEarlier] = useState<EarlierConversation[]>([]);
  useEffect(() => {
    if (!s || app.readOnly) return;
    let current = true;
    void app.attempt(async () => {
      const { conversations } = await app.transport.call("sessions.listEarlier", { projectId: s.projectId });
      if (current) setEarlier(conversations);
    });
    return () => {
      current = false;
    };
  }, [s?.projectId, conn.status]);
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  const usage = stats?.find((x) => x.id === sessionId);
  const rows: [string, string][] = [
    ["State", stateLine(s)],
    ["Background work", s.background > 0 ? String(s.background) : "none"],
    ["Process", usage ? processLine(usage) : "not running"],
    ["Session id", s.id],
    ["Provider", providerName(providers, s.provider)],
    ["Model and mode", modelLine(s.model, reported?.sessions.find((x) => x.id === sessionId)?.model, s.permissionMode)],
    ["Effort", s.effort ? `${s.effort} (set at start)` : "your setting"],
    ["Started", `by ${s.startedBy}`],
    ["Folder", s.checkout],
  ];
  return (
    <div class="page">
      <h2 class="page-title">{s.name}</h2>
      <dl class="facts facts-ruled">
        {rows.map(([k, v]) => (
          <Fragment key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </Fragment>
        ))}
      </dl>
      <div class="actions">
        <OwnerButton onClick={() => rename(app, s)}>
          Rename...
        </OwnerButton>
        <OwnerButton onClick={() => restart(app, s)}>
          {s.state === "exited" ? "Resume" : "Restart"}
        </OwnerButton>
        <OwnerButton variant="danger" onClick={() => end(app, s)}>
          {endLabel(s)}
        </OwnerButton>
      </div>
      <p class="muted">
        Closing a tab leaves the session running. Ending it stops Claude. You can resume the conversation, but not the turn in progress.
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
                <td>{visible(c.title)}</td>
                <td>{projects.find((p) => p.id === s.projectId)?.name}</td>
                <td>{day(new Date(c.updatedAt))}</td>
                <td>
                  <div class="actions">
                  <OwnerButton small variant="link" label={`Read ${visible(c.title)}`} onClick={() => readConversation(app, s.projectId, c)}>
                    Read
                  </OwnerButton>
                  <OwnerButton small label={`Resume ${visible(c.title)}`} onClick={() => void resume(app, s.projectId, c.conversationId)}>
                    Resume
                  </OwnerButton>
                  <OwnerButton small variant="link" label={`Fork ${visible(c.title)}`} onClick={() => void resume(app, s.projectId, c.conversationId, true)}>
                    Fork
                  </OwnerButton>
                  <OwnerButton small variant="link" label={`Export ${visible(c.title)}`} onClick={() => void exportTranscript(app, s.projectId, c.conversationId)}>
                    Export
                  </OwnerButton>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

/**
 * text while it is news: nothing at first, since the state is on the line
 * beside it and would be read twice, then a change for a few seconds, long
 * enough to be read out.
 */
function useSaidOnChange(text: string): string {
  const first = useRef(text);
  const [said, setSaid] = useState("");
  useEffect(() => {
    if (text === first.current) return;
    // The state the session is first read with is not news.
    const before = first.current;
    first.current = text;
    if (before === "") return;
    setSaid(text);
    const quiet = setTimeout(() => setSaid(""), 5000);
    return () => clearTimeout(quiet);
  }, [text]);
  return said;
}
