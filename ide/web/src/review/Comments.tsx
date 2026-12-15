// Comments on the lines of a diff, kept on the host as drafts, and the bar
// that sends them all to the session working in the checkout. Each diff view
// (the branch's, a file's uncommitted change, the phone's) gives the lines it
// shows to useCommenting and puts LineNumber and LineComments in its rows.
import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { LineRange, ReviewComment } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { createStore, useSelect, type Store } from "../app/store.ts";
import { useLoad } from "../app/load.ts";
import { Button, ErrorText, Select } from "../controls/index.ts";
import { opener } from "../controls/opener.ts";
import { refocus, refocusWhenGone } from "../controls/opener.ts";
import { plural, visible } from "../app/text.ts";
import { queueAfter } from "../sessions/actions.ts";
import { commentOrder, commentPlace, isDraft, lineKey, placeComments, placedAt, rangeOf, reviewPrompt, sentProgress, sentText, sessionsIn, shownText, type DiffLineAt } from "./draftComments.ts";
import { announce } from "../app/announce.tsx";
import { sameCheckout } from "../repos/repos.ts";
import { OwnerButton } from "../app/owner.tsx";
import "./review.css";

const noComments: ReviewComment[] = [];

/** The checkout's drafts, read again whenever any device changes them. */
function useDrafts(checkout: string): { comments: ReviewComment[]; error?: string | undefined } {
  const app = useApp();
  const { projectId } = useAppPick("projectId", "conn", "projects");
  const drafts = useLoad(() => app.transport.call("review.comments", { projectId: projectId!, checkout }).then((r) => r.comments), [projectId, checkout], {
    skip: app.watchOnly || !projectId,
    follow: (again) => [
      app.transport.on("review.changed", (e) => e.projectId === projectId && sameCheckout(e.checkout ?? "", checkout, app.project?.root ?? "") && again()),
    ],
  });
  return { comments: drafts.value ?? noComments, error: drafts.error };
}

export interface Commenting {
  checkout: string;
  comments: ReviewComment[];
  after: Map<string, ReviewComment[]>;
  outdated: ReviewComment[];
  /** Comments whose lines a commit since moved, unchanged: where they start now. */
  moved: Map<string, number>;
  /** The comments in the order the review lists them, those outdated last, for Next and Previous comment. */
  order: ReviewComment[];
  /** Draws the lines of a file a long review has not drawn yet. */
  reveal(path: string): void;
  /** The comment last moved to, by Next or Previous comment. */
  stepped: Store<{ at?: string | undefined }>;
  /** Why no comment can be written here, or nothing. */
  why?: string;
  /**
   * The new comment being written, and the line it was started on. A store,
   * so that starting one redraws the lines it covers, not every line.
   */
  drafting: Store<{ draft?: Draft | undefined }>;
  /** Starts a comment on a line, or with extend, stretches the one being written to it. */
  point(at: DiffLineAt, extend: boolean): void;
  cancel(): void;
  editing?: string;
  edit(id: string | undefined): void;
  error?: string;
}

interface Draft {
  from: DiffLineAt;
  range: LineRange;
}

const Context = createContext<Commenting | undefined>(undefined);
/** Read by a line drawn outside any review, which has no comment to start. */
const noDrafting = createStore<{ draft?: Draft | undefined }>({});
export const CommentsProvider = Context.Provider;

/**
 * whole: the lines are the whole review's, so a comment on a file not among
 * them is outdated, not another view's. reveal draws a file's lines where a
 * long review has not.
 */
export function useCommenting(checkout: string, lines: DiffLineAt[], o: { whole?: boolean; reveal?: (path: string) => void } = {}): Commenting {
  const app = useApp();
  const revealing = useRef(o.reveal);
  revealing.current = o.reveal;
  const [stepped] = useState(() => createStore<{ at?: string | undefined }>({}));
  const { comments, error } = useDrafts(checkout);
  const [drafting] = useState(() => createStore<{ draft?: Draft | undefined }>({}));
  const [editing, edit] = useState<string>();
  const shown = useMemo(() => shownText(lines), [lines]);
  const { after, outdated, moved } = useMemo(() => placeComments(comments, lines, { whole: o.whole }), [comments, lines, o.whole]);
  const order = useMemo(() => commentOrder(after, outdated, lines), [after, outdated, lines]);
  const why = app.whyReadOnly;
  // The same object while nothing in it changes: every line of the diff reads it.
  return useMemo(
    () => ({
      checkout,
      comments,
      after,
      outdated,
      moved,
      order,
      reveal: (path: string) => revealing.current?.(path),
      stepped,
      why,
      drafting,
      point: (at: DiffLineAt, extend: boolean) => {
        const { draft } = drafting.get();
        drafting.set({ draft: extend && draft ? { from: draft.from, range: rangeOf(shown, draft.from, at) } : { from: at, range: rangeOf(shown, at, at) } });
      },
      cancel: () => drafting.set({ draft: undefined }),
      editing,
      edit,
      error,
    }),
    [checkout, comments, after, outdated, moved, order, stepped, why, drafting, shown, editing, error],
  );
}

const inRange = (at: DiffLineAt, r: LineRange) => at.path === r.path && at.side === r.side && at.line >= r.line && at.line <= r.endLine;

/**
 * A line's number, which starts a comment on it. Shift extends the one being
 * written. tabbable false leaves it out of the Tab order, for a diff that
 * moves between its lines with the arrow keys.
 */
export function LineNumber({ at, class: cls, tabbable = true }: { at: DiffLineAt; class?: string; tabbable?: boolean }) {
  const c = useContext(Context);
  const picked = useSelect(c?.drafting ?? noDrafting, ({ draft }) => !!draft && inRange(at, draft.range)) ? " is-picked" : "";
  if (!c || c.why) return <span class={(cls ?? "diff-num") + picked}>{at.line}</span>;
  return (
    <button
      type="button"
      class={(cls ?? "diff-num") + " is-commentable" + picked}
      tabIndex={tabbable ? undefined : -1}
      data-line={lineKey(at)}
      aria-label={`Comment on ${at.side === "old" ? "removed " : ""}line ${at.line}`}
      title="Comment on this line. Shift-click another to comment on the lines between."
      onClick={(e) => c.point(at, e.shiftKey)}
    >
      {at.line}
    </button>
  );
}

/** The first element under the nearest ancestor of from that has one matching pick. */
function nearest(from: Element | null, pick: (root: Element) => HTMLElement | null | undefined): HTMLElement | undefined {
  for (let at = from?.parentElement; at; at = at.parentElement) {
    const found = pick(at);
    if (found) return found;
  }
  return undefined;
}

/** A comment's own element, found by its id from inside root. */
const commentIn = (root: Element, id: string) => [...root.querySelectorAll<HTMLElement>("[data-comment]")].find((el) => el.dataset.comment === id);

/** The button of a line's number, which starts a comment on it. */
const lineIn = (root: Element, key: string) => [...root.querySelectorAll<HTMLElement>("[data-line]")].find((el) => el.dataset.line === key);

/**
 * Writes a comment. Closed, it gives the focus back to what opened it: the
 * line's number, or for an edit the comment's own Edit button, drawn again in
 * its place.
 */
function Editor(p: { label: string; initial: string; editing?: string; save: (body: string) => Promise<void>; close: () => void }) {
  const [body, setBody] = useState(p.initial);
  const saving = useAction();
  const { busy, error } = saving;
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const back = opener();
    const place = field.current?.closest(".diff-comments, .comments-bar") ?? null;
    field.current?.focus();
    const id = p.editing;
    return () => refocus(back, () => (id && place ? commentIn(place, id)?.querySelector("button") : undefined));
  }, []);
  const save = async () => {
    if (!body.trim() || busy) return;
    await saving.run(async () => {
      await p.save(body);
      p.close();
    });
  };
  return (
    <div class="diff-comment is-editing">
      <textarea
        class="input"
        rows={3}
        aria-label={p.label}
        placeholder="Write a comment"
        value={body}
        ref={field}
        onInput={(e) => setBody(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
            e.preventDefault();
            void save();
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            p.close();
          }
        }}
      />
      {error && <ErrorText>{error}</ErrorText>}
      <div class="actions">
        <Button small variant="primary" busyLabel={busy ? "Saving..." : undefined} disabledReason={body.trim() ? undefined : "Write a comment"} onClick={() => void save()}>
          Comment
        </Button>
        <Button small onClick={p.close}>
          Cancel
        </Button>
      </div>
    </div>
  );
}

function Shown({ comment: x, outdated }: { comment: ReviewComment; outdated?: boolean }) {
  const app = useApp();
  useAppPick("projectId");
  const c = useContext(Context)!;
  const at = { projectId: app.state.projectId!, checkout: c.checkout };
  const box = useRef<HTMLDivElement>(null);
  if (c.editing === x.id) {
    return (
      <Editor
        label={`Edit the comment on ${visible(commentPlace(x))}`}
        initial={x.body}
        editing={x.id}
        save={async (body) => void (await app.transport.call("review.editComment", { ...at, id: x.id, body }))}
        close={() => c.edit(undefined)}
      />
    );
  }
  const place = visible(commentPlace(x));
  // Deleted, the comment takes the focused Delete with it: the focus goes to a
  // comment beside it, or else to the number of its first line.
  const remove = () => {
    const el = box.current;
    const beside = (el?.nextElementSibling ?? el?.previousElementSibling)?.querySelector<HTMLElement>("button");
    const line = nearest(el, (root) => lineIn(root, lineKey(x)));
    void app.attempt(async () => {
      await app.transport.call("review.deleteComments", { ...at, ids: [x.id] });
      if (el) refocusWhenGone(el, beside, line);
    });
  };
  const sent = !isDraft(x);
  // The button keeps the focus as its name changes, which a screen reader does not read out.
  const resolve = async (resolved: boolean) => {
    if (await app.attempt(() => app.transport.call("review.resolveComments", { ...at, ids: [x.id], resolved }))) {
      app.say(`${resolved ? "Resolved" : "Reopened"} the comment on ${place}.`);
    }
  };
  return (
    <div class={"diff-comment" + (outdated ? " is-outdated" : "") + (sent ? " is-sent" : "") + (x.resolved ? " is-resolved" : "")} data-comment={x.id} tabIndex={-1} ref={box}>
      {outdated && (
        <span class="muted">
          {visible(commentPlace(x))}, outdated: these lines have changed since
        </span>
      )}
      {sent && <span class="muted">{sentText(x)}</span>}
      <p class="diff-comment-body">{x.body}</p>
      {!c.why && (
        <div class="actions">
          {/* Sent, it is the session's to answer: it is resolved, not edited. */}
          {sent ? (
            <Button small variant="link" label={`${x.resolved ? "Reopen" : "Resolve"} the comment on ${place}`} onClick={() => void resolve(!x.resolved)}>
              {x.resolved ? "Reopen" : "Resolve"}
            </Button>
          ) : (
            <Button small variant="link" label={`Edit the comment on ${place}`} onClick={() => c.edit(x.id)}>
              Edit
            </Button>
          )}
          <Button small variant="link" label={`Delete the comment on ${place}`} onClick={remove}>
            Delete
          </Button>
        </div>
      )}
    </div>
  );
}

/** The comments that end on a line, and the one being written if it ends there. */
export function LineComments({ at }: { at: DiffLineAt }) {
  const c = useContext(Context);
  const key = lineKey(at);
  const writing = useSelect(c?.drafting ?? noDrafting, ({ draft }) => (draft && lineKey({ ...draft.range, line: draft.range.endLine }) === key ? draft.range : undefined));
  const here = c?.after.get(key);
  if (!c || (!here?.length && !writing)) return null;
  return <LineThread c={c} here={here ?? []} writing={writing} />;
}

/** A line's comments, and the one being written under it. */
function LineThread({ c, here, writing }: { c: Commenting; here: ReviewComment[]; writing: LineRange | undefined }) {
  const app = useApp();
  useAppPick("projectId");
  return (
    <div class="diff-comments">
      {here.map((x) => (
        <Shown key={x.id} comment={x} />
      ))}
      {writing && (
        <Editor
          key={lineKey({ ...writing, line: writing.line })}
          label={`Comment on ${visible(commentPlace(writing))}`}
          initial=""
          save={async (body) => void (await app.transport.call("review.addComment", { projectId: app.state.projectId!, checkout: c.checkout, ...writing, body }))}
          close={c.cancel}
        />
      )}
    </div>
  );
}

/** "Comment 2 of 5, on src/a.ts:12", or that there is no more that way. */
export function commentStepText(index: number, of: number, place: string, step: 1 | -1): string {
  if (index < 0) return `This is the ${step === 1 ? "last" : "first"} comment.`;
  return `Comment ${index + 1} of ${of}, on ${place}.`;
}

/**
 * Moves the focus to the next or previous comment from the one in hand: the
 * one focused, or else the one last moved to. A comment in a file a long
 * review has not drawn yet has it drawn first.
 */
export function stepComment(c: Commenting, root: ParentNode, step: 1 | -1): void {
  const focused = (document.activeElement as HTMLElement | null)?.closest<HTMLElement>("[data-comment]")?.dataset.comment;
  const from = c.order.findIndex((x) => x.id === (focused ?? c.stepped.get().at));
  const index = from < 0 ? (step === 1 ? 0 : c.order.length - 1) : from + step;
  const to = c.order[index];
  announce(commentStepText(to ? index : -1, c.order.length, to ? visible(commentPlace(placedAt(to, c.moved))) : "", step));
  if (!to) return;
  c.stepped.set({ at: to.id });
  const find = () => [...root.querySelectorAll<HTMLElement>("[data-comment]")].find((el) => el.dataset.comment === to.id);
  const land = (el: HTMLElement) => {
    el.focus();
    el.scrollIntoView?.({ block: "center" });
  };
  const there = find();
  if (there) return land(there);
  c.reveal(to.path);
  // Drawn on one of the review's next renders.
  const stop = performance.now() + 2000;
  const look = () => {
    const el = find();
    if (el) land(el);
    else if (performance.now() < stop) requestAnimationFrame(look);
  };
  requestAnimationFrame(look);
}

/** Next and Previous comment, with the count, for a review with comments. */
function CommentSteps({ c }: { c: Commenting }) {
  const at = useSelect(c.stepped, (s) => s.at);
  const index = c.order.findIndex((x) => x.id === at);
  if (c.order.length === 0) return null;
  const root = () => document.querySelector(".comments-bar")?.closest(".diff, .phone-review") ?? document;
  return (
    <div class="comments-steps">
      <span class="muted grow">{index < 0 ? plural(c.order.length, "comment") : `Comment ${index + 1} of ${c.order.length}`}</span>
      <Button small variant="link" hint="Alt+Shift+Up" onClick={() => stepComment(c, root(), -1)}>
        Previous comment
      </Button>
      <Button small variant="link" hint="Alt+Shift+Down" onClick={() => stepComment(c, root(), 1)}>
        Next comment
      </Button>
    </div>
  );
}

/**
 * How many drafts the checkout has, and how many sent comments are still
 * open, those whose lines have changed, and "Send to session", which types
 * the drafts into the session working there as one prompt and keeps them as
 * sent to it.
 */
export function CommentsBar() {
  const app = useApp();
  const c = useContext(Context);
  const { projectId } = useAppPick("projectId", "projects");
  const working = useSelect(app.store, (st) => (c ? sessionsIn(st.sessions ?? [], { projectId: st.projectId!, checkout: c.checkout }, app.project?.root ?? "") : []));
  const [chosen, setChosen] = useState<string>();
  const sending = useAction();
  const busy = sending.busy;
  const bar = useRef<HTMLDivElement>(null);
  const sendRow = useRef<HTMLDivElement>(null);
  if (!c || (c.comments.length === 0 && !c.error)) return null;
  const at = { projectId: projectId!, checkout: c.checkout };
  const target = working.find((s) => s.id === chosen) ?? working[0];
  // Sent comments wait in the session's queue until Claude is at its prompt.
  const why = c.why ?? (!target ? "No session works in this worktree" : undefined);
  const drafts = c.comments.filter(isDraft);
  const sent = c.comments.filter((x) => !isDraft(x));
  const openSent = sent.filter((x) => !x.resolved);
  const open = openSent.length;
  const progress = sentProgress(openSent, working);
  // Open comments whose lines changed after they were sent: most likely dealt with.
  const changed = c.outdated.filter((x) => !isDraft(x) && !x.resolved);
  const resolveChanged = async () => {
    const ids = changed.map((x) => x.id);
    if (await app.attempt(() => app.transport.call("review.resolveComments", { ...at, ids, resolved: true }))) app.say(`Resolved ${plural(ids.length, "comment")}.`);
  };
  const send = async () => {
    if (!target) return;
    const batch = drafts;
    let said = "";
    const ok = await sending.attempt(async () => {
      said = await queueAfter(app, target, reviewPrompt(batch, new Set(c.outdated.map((x) => x.id)), c.moved));
      await app.transport.call("review.markSent", { ...at, ids: batch.map((x) => x.id), to: target.name });
    });
    if (!ok) return;
    app.say(`${plural(batch.length, "comment")}: ${said} Resolve each once it is dealt with.`);
    // Send goes with the last draft: the focus stays on the bar, not the page.
    if (sendRow.current) refocusWhenGone(sendRow.current, bar.current);
  };
  return (
    <div class="comments-bar" role="region" aria-label="Review comments" tabIndex={-1} ref={bar}>
      {c.error && <ErrorText>{c.error}</ErrorText>}
      <CommentSteps c={c} />
      {sent.length > 0 && (
        <span class="muted">
          {plural(sent.length, "sent comment")}, {open} open{progress && `: ${progress}`}
        </span>
      )}
      {changed.length > 0 && (
        <div class="comments-send">
          <span class="grow">{changed.length === 1 ? "1 open comment is on lines changed since it was written" : `${changed.length} open comments are on lines changed since they were written`}</span>
          <OwnerButton small onClick={() => void resolveChanged()}>
            Resolve {changed.length === 1 ? "it" : `all ${changed.length}`}
          </OwnerButton>
        </div>
      )}
      {drafts.length > 0 && (
        <div class="comments-send" ref={sendRow}>
          <b class="grow">{plural(drafts.length, "draft comment")}</b>
          {working.length > 1 && (
            <Select label="Session" value={target!.id} options={working.map((s) => ({ value: s.id, label: s.name }))} onInput={setChosen} />
          )}
          <Button small variant="primary" disabledReason={why} busyLabel={busy ? "Sending..." : undefined} onClick={() => void send()}>
            {target ? `Send to ${target.name}` : "Send to session"}
          </Button>
        </div>
      )}
      {c.outdated.map((x) => (
        <Shown key={x.id} comment={x} outdated />
      ))}
    </div>
  );
}
