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
import { end, exportTranscript, readConversation, rename, restart, resume, sendEscape, sessionMenu, whyNoAttach, whyNoEnd, whyNoInterrupt } from "./actions.ts";
import { branchTitle, checkoutName, editedFiles, editedPath, imageTypes, processLine, resumingText, heardState, stateLine } from "./model.ts";
import { EditedFiles } from "./EditedFiles.tsx";
import { QueueForm, QueuedLine } from "./Queue.tsx";
import { useSessionAttach } from "./images.ts";
import { plural, visible } from "../app/text.ts";
import { useStats } from "./stats.ts";
import { headLine, modelLine } from "../usage/model.ts";
import { day } from "../app/time.ts";
import { BranchSummaryView } from "../review/BranchSummary.tsx";
import { OwnerButton } from "../app/owner.tsx";
import { LimitNotice } from "../limits/LimitNotice.tsx";
import { StuckNotice } from "./StuckNotice.tsx";
import { HelpersLine } from "./Helpers.tsx";

/** The session, drawn again only when it changes: another session's change leaves this tab as it is. */
function useSession(id: string): Session | undefined | null {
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
          <Announce text={heardState(s)} />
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
        <StuckNotice session={s} />
        <HelpersLine session={s} />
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
        <Banner tone="error" title="Claude exited">
          <span>The conversation is saved. The running turn is lost.</span>
          <OwnerButton small onClick={() => restart(app, s)}>
            Resume
          </OwnerButton>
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
        <OwnerButton variant="danger" disabledReason={whyNoEnd(s)} onClick={() => end(app, s)}>
          End session...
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
 * Opens the diff of a file the session edited, once the window is in the
 * session's folder. A session in one repository of a project of several has
 * its paths below that repository's folder.
 */
function showDiff(app: ReturnType<typeof useApp>, s: Session, path: string): void {
  app.open({ kind: "diff", path: editedPath(app.state.checkout || app.project?.root || "", s.checkout, path), checkout: app.state.checkout });
}

/** What the session did on its branch, with the branch's diff and merge a step away. */
export function SessionBranch({ sessionId }: { sessionId: string }) {
  const app = useApp();
  const s = useSession(sessionId);
  if (s === undefined) return <Loading text="Loading sessions..." />;
  if (s === null) return <Placeholder>This session is gone.</Placeholder>;
  // The diff and merge tabs are of the open project, which becomes the session's.
  const go = (then: () => void) => () => app.toSessionFolder(s, then);
  const links = [
    // The diff and the merge read the merge preview, which is an owner's.
    ...(app.watchOnly
      ? []
      : [
          { label: "Review", run: go(() => app.showReview(s.checkout)) },
          { label: "Merge...", run: go(() => app.open({ kind: "merge", checkout: s.checkout })) },
        ]),
  ];
  return (
    <div class="page">
      <h2 class="page-title">{branchTitle(s)}</h2>
      <BranchSummaryView
        projectId={s.projectId}
        checkout={s.checkout}
        links={links}
        level={3}
        showFile={app.watchOnly ? undefined : (path) => go(() => app.showReview(s.checkout, path))()}
      />
      <EditedFiles session={s} level={3} show={(f) => go(() => showDiff(app, s, f))()} />
    </div>
  );
}
