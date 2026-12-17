// An earlier conversation, read without resuming it, in a desk tab or a phone
// screen: what you and Claude said, a page at a time, with Resume, Fork and
// Export. Only an owner may read it.
import "./conversation.css";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Turn } from "../../../proto/ts/proto.ts";
import { Button, ErrorText, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { errorText } from "../app/errors.ts";
import { visible } from "../app/text.ts";
import { day } from "../app/time.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { useCurrent } from "../app/store.ts";
import { exportTranscript, resume } from "./actions.ts";

interface Pages {
  title: string;
  updatedAt: string;
  turns: Turn[];
  /** Where the next page starts; undefined after the last. */
  next: number | undefined;
}

/** Whether each message starts a turn, so is headed by who says it: Claude's turn is often several messages. */
export const speakerChanges = (turns: readonly Pick<Turn, "claude">[]): boolean[] =>
  turns.map((t, i) => i === 0 || !!t.claude !== !!turns[i - 1]!.claude);

/** The tools a message used, in a line. */
export const usedLine = (tools: readonly string[] | undefined) => (tools?.length ? `Used ${tools.join(", ")}.` : "");

/** The first of turns whose text says find, case aside, as a search of conversations matches it; -1 for none. */
export const firstSaying = (turns: readonly Pick<Turn, "text">[], find: string): number => {
  const q = find.toLowerCase();
  return turns.findIndex((t) => t.text.toLowerCase().includes(q));
};

/** text with its first stretch that says find marked, as the place a search found. */
function Marked(p: { text: string; find: string }) {
  const at = p.text.toLowerCase().indexOf(p.find.toLowerCase());
  if (at < 0) return <>{p.text}</>;
  const end = at + p.find.length;
  return (
    <>
      {p.text.slice(0, at)}
      <mark>{p.text.slice(at, end)}</mark>
      {p.text.slice(end)}
    </>
  );
}

export function ConversationTab(p: { projectId: string; conversationId: string; find?: string }) {
  const app = useApp();
  return <ConversationView {...p} open={(id) => app.openSession(id)} />;
}

/**
 * The conversation, opening a session it resumes, or that holds it, with
 * open. On the phone its buttons are full size. With find, the words of a
 * search, it reads on until a message says them, and shows that one.
 */
export function ConversationView(p: { projectId: string; conversationId: string; find?: string; open: (sessionId: string) => void; phone?: boolean }) {
  const app = useApp();
  const small = !p.phone;
  const { conn } = useAppPick("conn");
  const [pages, setPages] = useState<Pages>();
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const end = useRef<HTMLDivElement>(null);
  const held = useSelect(app.store, (st) => st.sessions?.find((s) => s.projectId === p.projectId && s.conversationId === p.conversationId), Object.is);
  // A page is read one at a time: a search reading on and the end coming into view can ask at once.
  const reading = useRef(false);
  const read = async (after?: number) => {
    if (reading.current) return;
    reading.current = true;
    setLoading(true);
    try {
      const r = await app.transport.call("sessions.turns", { projectId: p.projectId, conversationId: p.conversationId, after });
      setPages((was) => ({ title: r.title, updatedAt: r.updatedAt, turns: after && was ? [...was.turns, ...r.turns] : r.turns, next: r.next }));
      setError(undefined);
    } catch (e) {
      setError(errorText(e, app.machine));
    } finally {
      reading.current = false;
      setLoading(false);
    }
  };
  useEffect(() => {
    if (app.watchOnly || conn.status !== "connected" || pages) return;
    void read();
  }, [p.projectId, p.conversationId, conn.status]);
  // The next page loads as the end comes into view; More does it from the keyboard.
  const more = pages?.next !== undefined && !loading && !error ? () => void read(pages.next) : undefined;
  const next = useCurrent(more);
  useEffect(() => {
    const el = end.current;
    if (!el || !more || typeof IntersectionObserver === "undefined") return;
    const seen = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && next.current?.());
    seen.observe(el);
    return () => seen.disconnect();
  }, [!!more, !!pages]);
  // The message a search found, once a page holding it is read.
  const find = p.find?.trim() ?? "";
  const foundAt = find && pages ? firstSaying(pages.turns, find) : -1;
  const seeking = !!find && foundAt < 0 && pages?.next !== undefined && !error;
  useEffect(() => {
    if (seeking && !loading) void read(pages!.next);
  }, [seeking, loading, pages]);
  const foundTurn = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // Taken to it, with the focus, so the keyboard and a screen reader start there.
    foundTurn.current?.scrollIntoView?.({ block: "center" });
    foundTurn.current?.focus({ preventScroll: true });
  }, [foundAt, find]);
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  if (!pages)
    return error ? (
      <ErrorText>
        {error}{" "}
        <Button small={small} variant="link" onClick={() => void read()}>
          Try again
        </Button>
      </ErrorText>
    ) : (
      <Loading text="Loading the conversation..." />
    );
  const heads = speakerChanges(pages.turns);
  return (
    <div class={(p.phone ? "phone-page" : "page") + " conversation"}>
      <div class="conversation-head">
        <h2 class="page-title grow ellipsis">{visible(pages.title)}</h2>
        <span class="muted">{day(new Date(pages.updatedAt))}</span>
        {held ? (
          <Button small={small} onClick={() => p.open(held.id)}>
            Open session
          </Button>
        ) : (
          <>
            <OwnerButton small={small} onClick={() => void resume(app, p.projectId, p.conversationId, false, p.open)}>
              Resume
            </OwnerButton>
            {/* A new session on a copy: the conversation itself is left as it was. */}
            <OwnerButton small={small} variant="link" onClick={() => void resume(app, p.projectId, p.conversationId, true, p.open)}>
              Fork
            </OwnerButton>
          </>
        )}
        <OwnerButton small={small} variant="link" onClick={() => void exportTranscript(app, p.projectId, p.conversationId)}>
          Export
        </OwnerButton>
      </div>
      {find && foundAt < 0 && (seeking ? <Loading text={`Finding "${visible(find)}"...`} /> : !error && <Placeholder status>{`No message here says "${visible(find)}".`}</Placeholder>)}
      {/* On the desk the turns scroll in their own box, which the keyboard can scroll. */}
      <div class="conversation-turns" tabIndex={p.phone ? undefined : 0} role={p.phone ? undefined : "region"} aria-label={p.phone ? undefined : "What was said"}>
        {pages.turns.length === 0 && pages.next === undefined && <Placeholder>Nothing was said in this conversation.</Placeholder>}
        {pages.turns.map((t, i) => (
          <div
            class={"conversation-turn" + (t.claude ? " is-claude" : "") + (i === foundAt ? " is-found" : "")}
            key={i}
            ref={i === foundAt ? foundTurn : undefined}
            tabIndex={i === foundAt ? -1 : undefined}
          >
            {heads[i] && <h3 class="conversation-who">{t.claude ? "Claude" : "You"}</h3>}
            {t.text && <div class="conversation-text">{i === foundAt ? <Marked text={visible(t.text)} find={find} /> : visible(t.text)}</div>}
            {t.tools?.length ? <div class="muted conversation-tools">{usedLine(t.tools)}</div> : null}
          </div>
        ))}
        <div ref={end} class="conversation-end">
          {error ? (
            <ErrorText>
              {error}{" "}
              <Button small variant="link" onClick={() => void read(pages.next)}>
                Try again
              </Button>
            </ErrorText>
          ) : loading ? (
            <Loading text="Loading more..." />
          ) : more ? (
            <Button small variant="link" onClick={more}>
              More
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  );
}
