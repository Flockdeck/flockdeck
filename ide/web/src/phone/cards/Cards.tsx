// The cards of one session (p-choices to p-late). An answer is "sent" until
// Claude's own events say more.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Decision, PendingRequest, Session } from "../../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button, Input } from "../../controls/index.ts";
import "./cards.css";
import { card, openCount, settled, shown, type Card } from "./model.ts";

const now = () => new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });

export function Cards(p: { session: Session; onTerminal: () => void; onBack: () => void }) {
  const app = useApp();
  const { requests, answers } = useAppState();
  const seen = useRef(new Set<string>());
  for (const r of requests) {
    if (r.sessionId === p.session.id && (r.outcome === "open" || answers[r.id])) seen.current.add(r.id);
  }
  const list = shown(requests, p.session.id, seen.current);
  const open = openCount(requests, p.session.id);
  return (
    <div class="phone-page cards">
      {open > 1 && <b>{open} waiting</b>}
      {list.length === 0 && <p class="muted">Nothing here is waiting for an answer.</p>}
      {list.map((r, i) => (
        <RequestCard key={r.id} request={r} session={p.session} position={list.length > 1 ? `${i + 1} of ${list.length}` : undefined} />
      ))}
      {app.watchOnly && <p class="muted">This device can only watch, so it cannot answer.</p>}
      <Button onClick={p.onTerminal}>Show the terminal</Button>
      {open > 0 && <p class="muted">The same question is open there.</p>}
      {open === 0 && (
        <Button variant="link" onClick={p.onBack}>
          Back to sessions
        </Button>
      )}
    </div>
  );
}

function RequestCard(p: { request: PendingRequest; session: Session; position: string | undefined }) {
  const app = useApp();
  const { answers, conn } = useAppState();
  const r = p.request;
  const c = card(r, p.session.checkout);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [confirmedAt, setConfirmedAt] = useState<string>();
  const was = useRef(r.outcome);
  useEffect(() => {
    if (r.outcome === "confirmed" && was.current !== "confirmed") setConfirmedAt(now());
    was.current = r.outcome;
  }, [r.outcome]);

  const end = settled(r, c.title, answers[r.id], confirmedAt);
  if (end) {
    return (
      <section class={end.tone === "waiting" ? "req req-open" : "req"} aria-live="polite">
        <b>{end.heading}</b>
        {end.lines.map((l) => (
          <p key={l}>{l}</p>
        ))}
      </section>
    );
  }

  const answer = async (decision: Decision, extra: { reason?: string; choice?: string } = {}) => {
    setBusy(true);
    setError(undefined);
    try {
      await app.answer(r.id, { decision, at: now() }, extra);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  };
  const held = busy ? "Sending..." : undefined;
  const off = conn.status === "connected" ? undefined : "Not connected";
  const why = reason.trim() ? { reason: reason.trim() } : {};

  return (
    <section class="req req-open" aria-label={c.title}>
      {p.position && <span class="muted">{p.position}</span>}
      <b class="req-title">{c.title}</b>
      <Body card={c} />
      {c.question && <p>{c.question.text}</p>}
      {c.note && <p>{c.note}</p>}
      {!app.watchOnly && (
        <>
          {c.question && (
            <div class="req-choices">
              {c.question.choices.map((o) => (
                <div key={o.value}>
                  <Button busyLabel={held} disabledReason={off} onClick={() => void answer("choice", { choice: o.value })}>
                    {o.label}
                  </Button>
                  {o.description && <p class="muted">{o.description}</p>}
                </div>
              ))}
            </div>
          )}
          <div class="req-actions">
            {r.kind !== "question" && c.canAllow && (
              <Button variant="primary" busyLabel={held} disabledReason={off} onClick={() => void answer(r.kind === "plan" ? "approvePlan" : "allow")}>
                {r.kind === "plan" ? "Approve plan" : "Allow"}
              </Button>
            )}
            {r.kind === "question" ? (
              <Button busyLabel={held} disabledReason={off} onClick={() => void answer("dismiss")}>
                Dismiss the question
              </Button>
            ) : (
              <Button busyLabel={held} disabledReason={off} onClick={() => void answer("deny", why)}>
                {r.kind === "plan" ? "Reject" : "Deny"}
              </Button>
            )}
          </div>
          {r.kind !== "question" && (
            <>
              <Input label={r.kind === "plan" ? "Reason (optional)" : "Reason for denying (optional)"} value={reason} onInput={setReason} />
              <p class="muted">Claude reads the reason as a tool error. It may not act on it. To tell Claude what to do, type it in the terminal.</p>
            </>
          )}
        </>
      )}
      {error && (
        <p class="field-error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}

function Body({ card: c }: { card: Card }) {
  return (
    <>
      {c.parts.map((part, i) => (
        <div key={i}>
          {part.label && <span class="muted">{part.label}</span>}
          <pre class="req-body">
            {part.lines
              ? part.lines.map((l, n) => (
                  <div key={n} class={l.sign === "+" ? "req-add" : "req-del"}>
                    {l.sign} {l.text}
                  </div>
                ))
              : part.text}
          </pre>
        </div>
      ))}
    </>
  );
}
