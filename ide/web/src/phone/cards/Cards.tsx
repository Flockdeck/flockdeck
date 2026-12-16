// The cards of one session. An answer is "sent" until
// Claude's own events say more.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Decision, PendingRequest, Session } from "../../../../proto/ts/proto.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { whyHostCannot } from "../../app/hostcaps.ts";
import { Announce, Button, Checkbox, ErrorText, TextArea } from "../../controls/index.ts";
import type { AnswerExtra } from "../../sessions/requests.ts";
import "./cards.css";
import { openCount } from "./count.ts";
import { card, cardPositions, layoutKey, multiSep, pieces, settled, shown, size, type Asked, type Card, type Line } from "./model.ts";
import { clock } from "../../app/time.ts";
import { ownerOnly } from "../../devices/model.ts";
import { useMoved } from "../app/hold.ts";
import { draftKey, useDraft } from "../../app/draft.ts";
import { beside, focusable, refocusWhenGone, usable } from "../../controls/opener.ts";

/**
 * Once the control an answer was sent from has gone, as the card settles,
 * gives the focus to what comes after the request's holder (on the desk, the
 * waiting session's card, which goes as well), not to the page: the next
 * card's Allow, or the phone's Next. Then to the nearest control left.
 */
function focusOnAfterAnswer(box: HTMLElement | null): void {
  const at = document.activeElement;
  if (!(at instanceof HTMLElement) || !box?.contains(at)) return;
  const holder = at.closest(".card") ?? box;
  const next = () =>
    holder.isConnected ? [...document.querySelectorAll<HTMLElement>(focusable)].find((x) => usable(x) && !holder.contains(x) && holder.compareDocumentPosition(x) & Node.DOCUMENT_POSITION_FOLLOWING) : undefined;
  refocusWhenGone(at, next, ...beside(at).filter((x) => !holder.contains(x)));
}


const now = () => clock(new Date(), true);

// The cards a page has shown open, kept for as long as the page: a reconnect
// takes the screen away, and a card answered at the desk meanwhile must still
// say so when it comes back.
const seenBy = new WeakMap<object, Set<string>>();

/** Another session with cards to answer, and the way to it. */
export interface NextAsking {
  name: string;
  open: () => void;
}

export function Cards(p: { session: Session; onTerminal: () => void; onBack: () => void; next?: NextAsking }) {
  const app = useApp();
  const { requests, answers } = useAppPick("requests", "answers", "conn");
  let seen = seenBy.get(app);
  if (!seen) seenBy.set(app, (seen = new Set()));
  for (const r of requests) {
    if (r.sessionId === p.session.id && (r.outcome === "open" || answers[r.id])) seen.add(r.id);
  }
  // Those the controller has let go of are not shown again.
  for (const id of seen) if (!requests.some((r) => r.id === id)) seen.delete(id);
  const list = shown(requests, p.session.id, seen);
  const open = openCount(requests, p.session.id);
  const positions = cardPositions(list);
  // A tap meant for one card must not land on the Allow that moved under it.
  const moved = useMoved(layoutKey(list));
  // A question with no field for an answer of one's own is answered in the terminal.
  const asksQuestion = list.some((r) => r.kind === "question" && r.outcome === "open" && !card(r).own && !(card(r).questions && !whyHostCannot(app, "answers")));
  return (
    <div class="phone-page cards">
      {list.length === 0 && <p class="muted">Nothing here is waiting for an answer.</p>}
      <p class="sr" role="status">
        {open > 0 && (open === 1 ? "1 card waiting for an answer" : `${open} cards waiting for an answer`)}
      </p>
      {list.map((r) => (
        <RequestCard
          key={r.id}
          moved={moved}
          request={r}
          session={p.session}
          // The first one still open is drawn large and takes a reason.
          first={r.id === list.find((x) => x.outcome === "open")?.id}
          position={positions.get(r.id)}
        />
      ))}
      {app.watchOnly && <p class="muted">{ownerOnly}.</p>}
      {/* With this session answered, what comes next is first: the next one
          asking, then the list. The terminal comes after. */}
      {open === 0 && p.next && !app.watchOnly && (
        <Button variant="primary" onClick={p.next.open}>
          {`Next: ${p.next.name} is asking`}
        </Button>
      )}
      {open === 0 && (
        <Button onClick={p.onBack}>
          Back to sessions
        </Button>
      )}
      <div class="phone-link-line">
        <Button variant="link" onClick={p.onTerminal}>
          Show the terminal
        </Button>
        {open > 0 && !app.watchOnly && <p class="muted">You can also answer it there.</p>}
      </div>
      {asksQuestion && !app.watchOnly && <p class="muted">To answer several questions, or pick several choices, use the terminal.</p>}
    </div>
  );
}

/** One request as a card, answered in place. Needs you on the desktop shows a session's permission prompt with it. */
export function RequestCard(p: { moved: boolean; first: boolean; request: PendingRequest; session: Session; position: string | undefined }) {
  return (
    <div class="req-live">
      <RequestBody {...p} />
    </div>
  );
}

function RequestBody(p: { moved: boolean; first: boolean; request: PendingRequest; session: Session; position: string | undefined }) {
  const app = useApp();
  const { answers, conn } = useAppPick("answers", "conn");
  const r = p.request;
  const c = card(r, p.session.checkout);
  // Kept on the device as typed, as the phone's other fields are: a browser
  // that reloads the page after a long sleep, or for an update, keeps them.
  const [reason, setReason] = useDraft(app.storage, draftKey(app.machine, `reason.${r.id}`));
  const [own, setOwn] = useDraft(app.storage, draftKey(app.machine, `answer.${r.id}`));
  // Several questions' own words, by question, in one draft of the request.
  const [ownEach, setOwnEach] = useDraft(app.storage, draftKey(app.machine, `answers.${r.id}`));
  // Answered, here or elsewhere, a request's drafts are done with.
  useEffect(() => {
    if (r.outcome !== "open") (setReason(""), setOwn(""), setOwnEach(""));
  }, [r.outcome]);
  const sending = useAction();
  const { busy, error } = sending;
  const [confirmedAt, setConfirmedAt] = useState<string>();
  // An answer cut off by a drop: once connected again, a card still open was
  // not answered, so the old error goes and it can be answered again.
  useEffect(() => {
    if (conn.status === "connected") sending.setError(undefined);
  }, [conn.status]);
  const was = useRef(r.outcome);
  const box = useRef<HTMLElement>(null);
  useEffect(() => {
    if (r.outcome === "confirmed" && was.current !== "confirmed") setConfirmedAt(now());
    was.current = r.outcome;
  }, [r.outcome]);

  const end = settled(r, c.title, answers[r.id], confirmedAt);
  // Only the outcome is read out, once, as it replaces the buttons: not the
  // card, nor a button's Sending.... On the page while the card is open, so
  // that its words are read when they come.
  const said = <Announce text={end ? end.lines.map((l) => (/[.?!]$/.test(l) ? l : l + ".")).join(" ") : ""} />;
  if (end) {
    return (
      <>
        <section class={end.tone === "waiting" ? "req req-open" : "req"}>
          <span class="req-kicker">{end.heading}</span>
          {end.lines.map((l, i) => (
            <p key={l} class={i === 0 ? "req-title" : "muted"}>
              {l}
            </p>
          ))}
        </section>
        {said}
      </>
    );
  }

  const answer = (decision: Decision, extra: AnswerExtra = {}) => {
    focusOnAfterAnswer(box.current);
    return sending.run(() => app.answer(r.id, { decision, at: now() }, extra));
  };
  const held = busy ? "Sending..." : undefined;
  const off = conn.status !== "connected" ? "Not connected" : p.moved ? "The cards moved" : undefined;
  const why = reason.trim() ? { reason: reason.trim() } : {};

  return (
    <>
      <section class="req req-open" aria-label={c.title} ref={box}>
        {(p.position || r.kind !== "permission") && <span class="req-kicker">{p.position ?? (r.kind === "plan" ? "Plan ready" : "Claude asks")}</span>}
        {r.kind === "permission" && <b class="req-title">{c.title}</b>}
        <Body card={c} />
        {c.question && <b class="req-title">{c.question.text}</b>}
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
            {c.questions && (
              <QuestionsForm
                own={ownOf(ownEach)}
                setOwn={(each) => setOwnEach(Object.values(each).some((v) => v) ? JSON.stringify(each) : "")}
                questions={c.questions}
                held={held}
                off={off ?? whyHostCannot(app, "answers")}
                send={(answers) => void answer("choice", { answers })}
              />
            )}
            {c.own && (
              <form class="req-own" onSubmit={(e) => (e.preventDefault(), own.trim() && !off && !whyHostCannot(app, "typedAnswers") && void answer("choice", { choice: own.trim(), typed: true }))}>
                <TextArea label={c.question ? "Or your own answer" : "Your answer"} rows={2} value={own} onInput={setOwn} />
                <Button submit variant={c.question ? "secondary" : "primary"} busyLabel={held} disabledReason={off ?? whyHostCannot(app, "typedAnswers") ?? (own.trim() ? undefined : "Type an answer")}>
                  Send answer
                </Button>
              </form>
            )}
            <div class={r.kind === "question" || p.first ? "req-actions" : "req-actions req-actions-row"}>
              {r.kind !== "question" && c.canAllow && (
                <Button variant={p.first ? "primary" : "secondary"} busyLabel={held} disabledReason={off} onClick={() => void answer(r.kind === "plan" ? "approvePlan" : "allow")}>
                  {r.kind === "plan" ? "Approve plan" : "Allow"}
                </Button>
              )}
              {r.kind === "question" ? (
                <Button busyLabel={held} disabledReason={off} onClick={() => void answer("dismiss")}>
                  Dismiss the question
                </Button>
              ) : (
                <Button variant={p.first ? "danger" : "secondary"} busyLabel={held} disabledReason={off} onClick={() => void answer("deny", why)}>
                  {r.kind === "plan" ? "Reject" : "Deny"}
                </Button>
              )}
            </div>
            {r.kind !== "question" && p.first && (
              <>
                <input
                  class="input"
                  type="text"
                  aria-label={r.kind === "plan" ? "Reason (optional)" : "Reason for denying (optional)"}
                  placeholder={r.kind === "plan" ? "Reason (optional)" : "Reason for denying (optional)"}
                  value={reason}
                  onInput={(e) => setReason(e.currentTarget.value)}
                />
                {r.kind === "permission" && (
                  <p class="muted req-hint">To tell Claude what to do instead, type it in the terminal.</p>
                )}
              </>
            )}
          </>
        )}
        {error && (
          <ErrorText as="p">
            {error}
          </ErrorText>
        )}
      </section>
      {said}
    </>
  );
}

/**
 * Several questions, or one taking several choices, answered at once: a
 * single-select takes one choice or your own words, a multi-select any of
 * its choices. Send waits for every question.
 */
/** The own words of a draft of several answers; none from one that is not an object of strings. */
function ownOf(draft: string): Record<string, string> {
  try {
    const v = JSON.parse(draft || "{}") as unknown;
    return v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([, x]) => typeof x === "string")) : {};
  } catch {
    return {};
  }
}

function QuestionsForm(p: {
  questions: Asked[];
  held: string | undefined;
  off: string | undefined;
  send: (answers: Record<string, string>) => void;
  /** The own words typed for each question, by its key, kept as a draft. */
  own: Record<string, string>;
  setOwn: (own: Record<string, string>) => void;
}) {
  const [picks, setPicks] = useState<Record<string, string[]>>({});
  const own = p.own;
  const setOwn = (f: (x: Record<string, string>) => Record<string, string>) => p.setOwn(f(own));
  const answerOf = (q: Asked) => (q.multi ? q.choices.filter((c) => picks[q.key]?.includes(c.value)).map((c) => c.value).join(multiSep) : own[q.key]?.trim() || picks[q.key]?.[0] || "");
  const left = p.questions.filter((q) => !answerOf(q)).length;
  const pick = (q: Asked, value: string, on: boolean) =>
    setPicks((x) => ({ ...x, [q.key]: q.multi ? (on ? [...(x[q.key] ?? []), value] : (x[q.key] ?? []).filter((v) => v !== value)) : [value] }));
  return (
    <form class="req-questions" onSubmit={(e) => (e.preventDefault(), !left && !p.off && p.send(Object.fromEntries(p.questions.map((q) => [q.key, answerOf(q)]))))}>
      {p.questions.map((q, i) => (
        <fieldset key={q.key} class="req-question">
          <legend class="req-title">
            {p.questions.length > 1 && <span class="muted">{`${i + 1} of ${p.questions.length}: `}</span>}
            {q.text}
            {q.multi && <span class="muted"> Pick any.</span>}
          </legend>
          {q.choices.map((c) => (
            <div key={c.value}>
              {q.multi ? (
                <Checkbox label={c.label} checked={!!picks[q.key]?.includes(c.value)} onChange={(on) => pick(q, c.value, on)} />
              ) : (
                <label class="check">
                  <input type="radio" name={`q${i}`} checked={!own[q.key]?.trim() && picks[q.key]?.[0] === c.value} onChange={() => (pick(q, c.value, true), setOwn((x) => ({ ...x, [q.key]: "" })))} />
                  <span>{c.label}</span>
                </label>
              )}
              {c.description && <p class="muted">{c.description}</p>}
            </div>
          ))}
          {!q.multi && <TextArea label="Or your own answer" rows={1} value={own[q.key] ?? ""} onInput={(v) => setOwn((x) => ({ ...x, [q.key]: v }))} />}
        </fieldset>
      ))}
      <Button submit variant="primary" busyLabel={p.held} disabledReason={p.off ?? (left ? (left === 1 && p.questions.length === 1 ? "Pick an answer" : `Answer ${left === p.questions.length ? "every question" : `the ${left} left`}`) : undefined)}>
        Send answers
      </Button>
    </form>
  );
}

const blankRun = (n: number, sign = "") => <div class="req-blank">{`${sign} [${n} blank lines]`.trim()}</div>;

// Allow comes after this, and nothing here scrolls or clips: the whole input is
// on the page.
function Body({ card: c }: { card: Card }) {
  return (
    <>
      {c.parts.map((part, i) => {
        const whole = part.lines ? part.lines.map((l) => l.text).join("\n") : (part.text ?? "");
        // How much there is to read matters only when it runs past a screen.
        const long = whole.length > 500 || whole.split("\n").length > 12;
        const about = [part.label, long ? size(whole) : undefined].filter(Boolean).join(", ");
        return (
          <div key={i}>
            {about && <span class="muted">{about}</span>}
            <pre class={c.prose ? "req-body req-prose" : "req-body"}>
              {part.lines
                ? signedRuns(part.lines)
                : pieces(whole).map((x, n) => <div key={n}>{"blank" in x ? blankRun(x.blank) : x.text}</div>)}
            </pre>
          </div>
        );
      })}
    </>
  );
}

// The removed and added halves of a diff are collapsed apart.
function signedRuns(lines: readonly Line[]) {
  return (["−", "+"] as const).flatMap((sign) => {
    const own = lines.filter((l) => l.sign === sign);
    if (own.length === 0) return [];
    return pieces(own.map((l) => l.text).join("\n")).map((x, n) => (
      <div key={sign + n} class={sign === "+" ? "req-add" : "req-del"}>
        {"blank" in x ? blankRun(x.blank, sign) : x.text.split("\n").map((t, m) => <div key={m}>{`${sign} ${t}`}</div>)}
      </div>
    ));
  });
}
