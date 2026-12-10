// Comments on the lines of a diff, kept on the host as drafts, and the bar
// that sends them all to the session working in the checkout. Each diff view
// (the branch's, a file's uncommitted change, the phone's) gives the lines it
// shows to useCommenting and puts LineNumber and LineComments in its rows.
import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { LineRange, ReviewComment } from "../../../proto/ts/proto.ts";
import { useApp, useAppState, useLatest } from "../app/ctx.ts";
import { Button, ErrorText, Select } from "../controls/index.ts";
import { plural } from "../app/text.ts";
import { say, whyNotSay } from "../sessions/say.ts";
import { commentPlace, lineKey, placeComments, rangeOf, reviewPrompt, sessionsIn, shownText, type DiffLineAt } from "./draftComments.ts";
import { sameCheckout } from "./model.ts";
import "./review.css";

/** The checkout's drafts, read again whenever any device changes them. */
function useDrafts(checkout: string): { comments: ReviewComment[]; error?: string } {
  const app = useApp();
  const { projectId, conn } = useAppState();
  const [comments, setComments] = useState<ReviewComment[]>([]);
  const [error, setError] = useState<string>();
  const ask = useLatest();
  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly || !projectId) return;
    const read = () => {
      const wanted = ask();
      app.transport.call("review.comments", { projectId, checkout }).then(
        (r) => wanted() && (setComments(r.comments), setError(undefined)),
        (e: Error) => wanted() && setError(e.message),
      );
    };
    read();
    return app.transport.on("review.changed", (e) => e.projectId === projectId && sameCheckout(e.checkout ?? "", checkout, app.project?.root ?? "") && read());
  }, [projectId, checkout, conn.status]);
  return { comments, error };
}

interface Commenting {
  checkout: string;
  comments: ReviewComment[];
  after: Map<string, ReviewComment[]>;
  outdated: ReviewComment[];
  /** Why no comment can be written here, or nothing. */
  why?: string;
  /** The new comment being written, and the line it was started on. */
  draft?: { from: DiffLineAt; range: LineRange };
  /** Starts a comment on a line, or with extend, stretches the one being written to it. */
  point(at: DiffLineAt, extend: boolean): void;
  cancel(): void;
  editing?: string;
  edit(id: string | undefined): void;
  error?: string;
}

const Context = createContext<Commenting | undefined>(undefined);
export const CommentsProvider = Context.Provider;

export function useCommenting(checkout: string, lines: DiffLineAt[]): Commenting {
  const app = useApp();
  const { comments, error } = useDrafts(checkout);
  const [draft, setDraft] = useState<Commenting["draft"]>();
  const [editing, edit] = useState<string>();
  const shown = useMemo(() => shownText(lines), [lines]);
  const { after, outdated } = useMemo(() => placeComments(comments, lines), [comments, lines]);
  return {
    checkout,
    comments,
    after,
    outdated,
    why: app.whyReadOnly,
    draft,
    point: (at, extend) => setDraft(extend && draft ? { from: draft.from, range: rangeOf(shown, draft.from, at) } : { from: at, range: rangeOf(shown, at, at) }),
    cancel: () => setDraft(undefined),
    editing,
    edit,
    error,
  };
}

const inRange = (at: DiffLineAt, r: LineRange) => at.path === r.path && at.side === r.side && at.line >= r.line && at.line <= r.endLine;

/** A line's number, which starts a comment on it. Shift extends the one being written. */
export function LineNumber({ at, class: cls }: { at: DiffLineAt; class?: string }) {
  const c = useContext(Context);
  const picked = c?.draft && inRange(at, c.draft.range) ? " is-picked" : "";
  if (!c || c.why) return <span class={(cls ?? "diff-num") + picked}>{at.line}</span>;
  return (
    <button
      type="button"
      class={(cls ?? "diff-num") + " is-commentable" + picked}
      aria-label={`Comment on ${at.side === "old" ? "removed " : ""}line ${at.line}`}
      title="Comment on this line. Shift-click another to comment on the lines between."
      onClick={(e) => c.point(at, e.shiftKey)}
    >
      {at.line}
    </button>
  );
}

function Editor(p: { label: string; initial: string; save: (body: string) => Promise<void>; close: () => void }) {
  const [body, setBody] = useState(p.initial);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const field = useRef<HTMLTextAreaElement>(null);
  useEffect(() => field.current?.focus(), []);
  const save = async () => {
    if (!body.trim() || busy) return;
    setBusy(true);
    try {
      await p.save(body);
      p.close();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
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
  const c = useContext(Context)!;
  const at = { projectId: app.state.projectId!, checkout: c.checkout };
  if (c.editing === x.id) {
    return (
      <Editor
        label={`Edit the comment on ${commentPlace(x)}`}
        initial={x.body}
        save={async (body) => void (await app.transport.call("review.editComment", { ...at, id: x.id, body }))}
        close={() => c.edit(undefined)}
      />
    );
  }
  return (
    <div class={"diff-comment" + (outdated ? " is-outdated" : "")}>
      {outdated && (
        <span class="muted">
          {commentPlace(x)}, outdated: these lines have changed since
        </span>
      )}
      <p class="diff-comment-body">{x.body}</p>
      {!c.why && (
        <div class="actions">
          <Button small variant="link" onClick={() => c.edit(x.id)}>
            Edit
          </Button>
          <Button small variant="link" onClick={() => void app.attempt(() => app.transport.call("review.deleteComments", { ...at, ids: [x.id] }))}>
            Delete
          </Button>
        </div>
      )}
    </div>
  );
}

/** The comments that end on a line, and the one being written if it ends there. */
export function LineComments({ at }: { at: DiffLineAt }) {
  const app = useApp();
  const c = useContext(Context);
  if (!c) return null;
  const here = c.after.get(lineKey(at)) ?? [];
  const writing = c.draft && lineKey({ ...c.draft.range, line: c.draft.range.endLine }) === lineKey(at) ? c.draft.range : undefined;
  if (here.length === 0 && !writing) return null;
  return (
    <div class="diff-comments">
      {here.map((x) => (
        <Shown key={x.id} comment={x} />
      ))}
      {writing && (
        <Editor
          key={lineKey({ ...writing, line: writing.line })}
          label={`Comment on ${commentPlace(writing)}`}
          initial=""
          save={async (body) => void (await app.transport.call("review.addComment", { projectId: app.state.projectId!, checkout: c.checkout, ...writing, body }))}
          close={c.cancel}
        />
      )}
    </div>
  );
}

/**
 * How many drafts the checkout has, those whose lines have changed, and
 * "Send to session", which types them all into the session working there as
 * one prompt and then deletes them.
 */
export function CommentsBar() {
  const app = useApp();
  const c = useContext(Context);
  const { sessions = [], projectId } = useAppState();
  const [chosen, setChosen] = useState<string>();
  const [busy, setBusy] = useState(false);
  if (!c || (c.comments.length === 0 && !c.error)) return null;
  const at = { projectId: projectId!, checkout: c.checkout };
  const working = sessionsIn(sessions, at, app.project?.root ?? "");
  const target = working.find((s) => s.id === chosen) ?? working[0];
  const why = c.why ?? (!target ? "No session works in this worktree" : whyNotSay(target));
  const send = async () => {
    if (!target) return;
    setBusy(true);
    const sent = c.comments;
    const ok = await app.attempt(async () => {
      await say(app, target, reviewPrompt(sent, new Set(c.outdated.map((x) => x.id))));
      await app.transport.call("review.deleteComments", { ...at, ids: sent.map((x) => x.id) });
    });
    setBusy(false);
    if (ok) app.say(`Sent ${plural(sent.length, "comment")} to ${target.name}.`);
  };
  return (
    <div class="comments-bar" role="region" aria-label="Review comments">
      {c.error && <ErrorText>{c.error}</ErrorText>}
      {c.comments.length > 0 && (
        <div class="comments-send">
          <b class="grow">{plural(c.comments.length, "draft comment")}</b>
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
