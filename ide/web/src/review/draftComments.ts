// Comments on a diff: where each one shows, the prompt that sends the drafts
// to a session, and what a sent one says of its sending.
import type { DiffSide, LineRange, ReviewComment, Session } from "../../../proto/ts/proto.ts";
import { sameCheckout } from "../repos/repos.ts";
import { clock, day } from "../app/time.ts";
import { visible } from "../app/text.ts";

/** Whether a comment is still a draft: not sent to a session yet. */
export const isDraft = (c: ReviewComment) => !c.sentAt;

/** "Sent to Moves at 14:05", with the day when it was not today. */
export function sentText(c: ReviewComment, now = new Date()): string {
  const at = new Date(c.sentAt!);
  const when = at.toDateString() === now.toDateString() ? clock(at) : `${day(at)}, ${clock(at)}`;
  return `Sent to ${visible(c.sentTo ?? "")} at ${when}${c.resolved ? ", resolved" : ""}`;
}

/** A line a diff view shows, as a comment names it. */
export interface DiffLineAt {
  path: string;
  side: DiffSide;
  line: number;
  text: string;
}

// not shown: an id
export const lineKey = (at: { path: string; side: DiffSide; line: number }) => `${at.side}:${at.line}:${at.path}`;

/** The text of each line shown, by lineKey. */
export const shownText = (lines: DiffLineAt[]) => new Map(lines.map((l) => [lineKey(l), l.text]));

/**
 * The lines from one to the other, either way round, when both are on the same
 * side of the same file and every line between is shown. Otherwise the one
 * line to, which is where the user last pointed.
 */
export function rangeOf(shown: Map<string, string>, from: DiffLineAt, to: DiffLineAt): LineRange {
  const one = { path: to.path, side: to.side, line: to.line, endLine: to.line, lines: [to.text] };
  if (from.path !== to.path || from.side !== to.side) return one;
  const [first, last] = from.line <= to.line ? [from.line, to.line] : [to.line, from.line];
  const lines: string[] = [];
  for (let n = first; n <= last; n++) {
    const text = shown.get(lineKey({ ...to, line: n }));
    if (text === undefined) return one;
    lines.push(text);
  }
  return { path: to.path, side: to.side, line: first, endLine: last, lines };
}

/** Whether the lines a comment was written on are shown, as they were. */
const current = (c: LineRange, shown: Map<string, string>) => c.lines.every((text, i) => shown.get(lineKey({ ...c, line: c.line + i })) === text);

/**
 * Where the lines a comment was written on are now, when a commit since moved
 * them but left them as they were: the nearest place where the same lines
 * run, on the same side of the same file; undefined if there is none.
 */
function movedTo(c: LineRange, lines: readonly DiffLineAt[], shown: Map<string, string>): number | undefined {
  let best: number | undefined;
  for (const l of lines) {
    if (l.path !== c.path || l.side !== c.side || l.text !== c.lines[0]) continue;
    if (!current({ ...c, line: l.line }, shown)) continue;
    if (best === undefined || Math.abs(l.line - c.line) < Math.abs(best - c.line)) best = l.line;
  }
  return best;
}

/** Where a comment's lines are now: c itself, or c moved to the line its lines start on. */
export const placedAt = (c: ReviewComment, moved: ReadonlyMap<string, number>): ReviewComment => {
  const line = moved.get(c.id);
  return line === undefined ? c : { ...c, line, endLine: line + c.lines.length - 1 };
};

/**
 * Where the drafts on the files a view shows go: after the last of their
 * lines, where they are or where a commit since moved them unchanged; or,
 * where those lines have changed or gone, among the outdated. Drafts on
 * files the view does not show are left out, unless it shows the whole
 * review: a file gone from it is gone from the branch's changes.
 */
export function placeComments(
  comments: ReviewComment[],
  lines: DiffLineAt[],
  o: { whole?: boolean } = {},
): { after: Map<string, ReviewComment[]>; outdated: ReviewComment[]; moved: Map<string, number> } {
  const shown = shownText(lines);
  const paths = new Set(lines.map((l) => l.path));
  const after = new Map<string, ReviewComment[]>();
  const outdated: ReviewComment[] = [];
  const moved = new Map<string, number>();
  for (const c of comments) {
    if (!paths.has(c.path) && !o.whole) continue;
    if (!current(c, shown)) {
      const to = movedTo(c, lines, shown);
      if (to === undefined) {
        outdated.push(c);
        continue;
      }
      moved.set(c.id, to);
    }
    const key = lineKey({ ...c, line: placedAt(c, moved).endLine });
    after.set(key, [...(after.get(key) ?? []), c]);
  }
  return { after, outdated, moved };
}

/** The comments in the order the review lists their lines, those outdated after them. */
export function commentOrder(after: ReadonlyMap<string, ReviewComment[]>, outdated: readonly ReviewComment[], lines: readonly DiffLineAt[]): ReviewComment[] {
  const out: ReviewComment[] = [];
  for (const l of lines) out.push(...(after.get(lineKey(l)) ?? []));
  return [...out, ...outdated];
}

/** "src/a.ts:12" or "src/a.ts:3-5", and what kind of lines they are. */
export function commentPlace(c: LineRange): string {
  // not shown: the session is sent the path as it is; the page shows it through visible()
  const lines = c.line === c.endLine ? `${c.path}:${c.line}` : `${c.path}:${c.line}-${c.endLine}`;
  return c.side === "old" ? `${lines} (${c.line === c.endLine ? "a removed line" : "removed lines"})` : lines;
}

const quoted = 3;

/**
 * The drafts as one prompt, file by file, each with the lines it is on quoted
 * the way a reviewer would. outdated names those whose lines have changed since;
 * moved, where the lines of others are now.
 */
export function reviewPrompt(comments: ReviewComment[], outdated: ReadonlySet<string>, moved: ReadonlyMap<string, number> = new Map()): string {
  // Lines a commit moved are named where they are now.
  const sorted = comments.map((c) => placedAt(c, moved)).sort((a, b) => a.path.localeCompare(b.path) || a.line - b.line);
  const many = comments.length > 1;
  const parts = sorted.map((c, i) => {
    const quote = c.lines.slice(0, quoted).map((l) => `> ${l}`);
    if (c.lines.length > quoted) quote.push("> ...");
    const changed = outdated.has(c.id) ? " (these lines have changed since)" : "";
    // Numbered, so that the reply can say which it dealt with.
    return [`${many ? `${i + 1}. ` : ""}${commentPlace(c)}${changed}`, ...quote, c.body].join("\n");
  });
  const ask = many
    ? `left ${comments.length} comments. Please address each one, then say by number which you changed, and for any you did not, why.`
    : "left a comment. Please address it, then say what you changed, or why you did not.";
  return [`I reviewed the diff of this worktree and ${ask}`, ...parts].join("\n\n");
}

/**
 * What became of the open comments sent to a session, from the session as it
 * is now: it has them queued, works on them, waits for the person, or has
 * ended the turn they were sent for and is to be read. "" when none is open
 * or the session is gone.
 */
export function sentProgress(open: readonly ReviewComment[], sessions: readonly Session[]): string {
  const last = open.reduce<ReviewComment | undefined>((a, c) => (!a || c.sentAt! > a.sentAt! ? c : a), undefined);
  const s = last && sessions.find((x) => x.name === last.sentTo);
  if (!s) return "";
  const name = visible(s.name);
  if (s.queued) return `${name} gets them once it is at its prompt`;
  if (s.state === "working" || s.state === "starting") return `${name} is working on them`;
  if (s.state === "waiting" || s.state === "limited") return `${name} is waiting for you`;
  // A turn that ended after they were sent is the one they were sent for.
  return s.stateSince > last!.sentAt! ? `${name} has finished: read its reply, then resolve each one it dealt with` : "";
}

/** The sessions that work in a checkout, running or not, oldest first. */
export const sessionsIn = (sessions: Session[], at: { projectId: string; checkout: string }, root: string) =>
  sessions.filter((s) => s.projectId === at.projectId && s.state !== "exited" && sameCheckout(s.checkout, at.checkout, root));
