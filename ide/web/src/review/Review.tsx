// The Review tool window (checks and the merge card), the branch's diff and the
// "Confirm merge" tab.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { Fragment, type ComponentChildren } from "preact";
import { memo } from "preact/compat";
import { useCurrent } from "../app/store.ts";
import type { CheckOutput } from "../../../proto/ts/proto.ts";
import { Announce, Button, Checkbox, Placeholder, ErrorText } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { useOpen } from "../app/open.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { MergeCard } from "./merge/MergeCard.tsx";
import { branchFiles, fileStatText, noLinesText, pairFiles, runOf, selfMerge, status, type DiffFile } from "./model.ts";
import { MaxReviewFiles, type ReviewFile } from "../../../proto/ts/proto.ts";
import type { Hunk } from "./undo.ts";
import { useBranchSummary, useChecks, useMerge } from "./use.ts";
import { CommitList } from "./BranchSummary.tsx";
import { CommentsBar, CommentsProvider, LineComments, LineNumber, stepComment, useCommenting, type Commenting } from "./Comments.tsx";
import type { DiffLineAt } from "./draftComments.ts";
import { changedSinceViewed, isViewed, readViewed, setViewed, viewedKey, viewedText } from "./viewed.ts";
import { askUndoHunk, hunksOf, where } from "./undo.ts";
import { changesOf, drawMargin, drawnFirst, drawsLater, foldFrom, linesOf, stepChange, type ChangeAt } from "./later.ts";
import { visible } from "../app/text.ts";
import { diffMove, focusAgainst, landedText, stepFrom } from "./keys.ts";
import { announce } from "../app/announce.tsx";
import { isMac } from "../app/ctx.ts";
import { shortId } from "../gitlog/model.ts";
import "./review.css";
import { useContext } from "preact/hooks";
import { RemoteContext } from "../devices/Remote.tsx";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { errorText } from "../app/errors.ts";
import { HostError } from "../net/transport.ts";
import { pathsIn } from "../term/links.ts";

/** What Checks says with none: what a check is, and where checks are listed. */
export const noChecksText = "No checks yet. Checks are commands, such as tests or a linter, that run before a merge. Each is a name and a command in .flockdeck/checks.json.";

/** Where a project lists its checks, and what Create checks.json starts it with: one check to name and fill in. */
export const checksFile = ".flockdeck/checks.json";
export const checksOnBranchText = "Made .flockdeck/checks.json in the project folder. A branch has its checks once it has the committed file.";
export const checksStarter = '{\n  "checks": [\n    { "name": "tests", "command": "" }\n  ]\n}\n';

export function ReviewTool() {
  const app = useApp();
  useEffect(() => app.statusNow(), []);
  const { projectId } = useAppPick("reviewCheckout", "projectId", "projects", "repos", "repo", "checkout");
  const checkout = app.reviewAt();
  return (
    <>
      <ToolHeader title="Review" />
      <div class="tool-body">{app.project && <Checks key={projectId + checkout} checkout={checkout} />}</div>
    </>
  );
}

/**
 * A check's output with the files it names as links that open them at their
 * lines, in the checkout the check ran on. A check runs at the top of that
 * checkout, so a relative path is one of its files; an absolute path is left
 * as text.
 */
function Linked({ text, checkout }: { text: string; checkout: string }) {
  const app = useApp();
  return (
    <>
      {text.split("\n").map((line, i) => {
        const parts: ComponentChildren[] = [];
        let at = 0;
        for (const p of pathsIn(line)) {
          if (p.path.startsWith("/") || /^[A-Za-z]:/.test(p.path)) continue;
          const path = p.path.replace(/^\.\//, "");
          parts.push(visible(line.slice(at, p.start)));
          parts.push(
            <a key={p.start} href="#" onClick={(e) => (e.preventDefault(), app.open({ kind: "file", path, checkout, ...(p.line && { line: p.line }) }))}>
              {visible(p.url)}
            </a>,
          );
          at = p.end;
        }
        parts.push(visible(line.slice(at)));
        return (
          <Fragment key={i}>
            {i > 0 && "\n"}
            {parts}
          </Fragment>
        );
      })}
    </>
  );
}

function Checks({ checkout }: { checkout: string }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId", "conn", "projects");
  const { value: checks, error, setError, again } = useChecks(checkout);
  const [shown, setShown] = useState<{ name: string; output: CheckOutput }>();
  const at = { projectId: projectId!, checkout };

  // The merge card reads its preview while the checks are read, not after
  // them: over the relay each is a round trip. Its key keeps it across.
  if (!checks) {
    return (
      <div class="review-pad">
        {error ? <ErrorText>{error}</ErrorText> : <Loading text="Loading checks..." />}
        <MergeCard key="merge" checkout={checkout} />
      </div>
    );
  }

  const run = async () => {
    setError(undefined);
    try {
      await app.transport.call("checks.run", at);
      await again();
    } catch (e) {
      setError(errorText(e, app.machine));
    }
  };

  const allow = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Run these checks for ${app.project?.name}?`,
        text: "The file .flockdeck/checks.json in this project lists:",
        code: checks.checks.map((c) => c.command).join("\n"),
        note: `They run on ${app.machine} with your permissions.`,
        action: "Allow and run",
        busy: "Starting...",
        run: async () => {
          await app.transport.call("checks.allow", { ...at, hash: checks.hash! });
          await run();
        },
      },
    });

  const open = async (name: string, logFile: string) => {
    try {
      setShown({ name, output: await app.transport.call("checks.output", { projectId: projectId!, logFile }) });
    } catch (e) {
      setError(errorText(e, app.machine));
    }
  };

  // Checks are the project's: the file goes in the project folder, not on a branch under review.
  // Its folder may be there already, for worktrees; the file opens either way, to fill in.
  const createChecks = async () => {
    setError(undefined);
    const main = { projectId: projectId!, checkout: "" };
    try {
      await app.transport.call("files.create", { ...main, path: ".flockdeck", kind: "dir" }).catch(() => undefined);
      await app.transport.call("files.create", { ...main, path: checksFile, kind: "file", content: checksStarter });
    } catch (e) {
      if (!(e instanceof HostError && /exists/i.test(e.message))) return setError(errorText(e, app.machine));
    }
    app.open({ kind: "file", path: checksFile, checkout: "" });
    // Each branch's checks are read from its own copy of the file.
    if (checkout !== "") app.say(checksOnBranchText);
  };

  const running = checks.runs.some((r) => r.running);
  return (
    <div class="review-pad">
      <h3 class="review-heading">Checks</h3>
      {checks.problem && <ErrorText>{checks.problem}</ErrorText>}
      {!checks.problem && checks.checks.length === 0 && (
        <Placeholder action={app.watchOnly ? undefined : { label: "Create checks.json", run: () => void createChecks() }}>{noChecksText}</Placeholder>
      )}
      {checks.checks.map((c) => {
        const r = runOf(checks, c.name);
        const s = status(r);
        return (
          <div class="check-row" key={c.name} title={c.command}>
            <span class={`check-dot is-${s.replace(" ", "-")}`} aria-hidden="true" />
            <span class="grow">
              {c.name}
              {s === "passed" ? <span class="sr">, passed</span> : `, ${s}`}
            </span>
            {r && !r.running && (
              <Button small variant="link" onClick={() => void open(c.name, r.logFile)}>
                Output
              </Button>
            )}
          </div>
        );
      })}
      {checks.checks.length > 0 && (
        <div class="actions">
          <OwnerButton
            small
            disabledReason={running ? "Running" : checks.dirty ? "Commit your changes first. Checks run on a commit." : undefined}
            onClick={() => (checks.allowed ? void run() : allow())}
          >
            Run checks
          </OwnerButton>
          <span class="muted">on {shortId(checks.commit)}</span>
        </div>
      )}
      {checks.dirty && <span class="muted">There are uncommitted changes.</span>}
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
      {shown && (
        <>
          <b>Output of {shown.name}</b>
          {shown.output.truncated && <span class="muted">Only the end is shown.</span>}
          <pre class="output">{shown.output.text ? <Linked text={shown.output.text} checkout={checkout} /> : "No output."}</pre>
        </>
      )}
      <MergeCard key="merge" checkout={checkout} />
    </div>
  );
}

/**
 * One file of a review diff: its name and counts, then its hunks, or where
 * they were too large to send, a way to see it in Compare against
 * compareWith. With undo, each hunk can be undone; with viewed, the file can
 * be marked viewed and folds away. Without either, as for work not committed
 * yet, its lines are only shown.
 */
// Drawn again only when its own props change: marking one file viewed, of a
// thousand, redraws that file.
const ReviewFileView = memo(function ReviewFileView(p: {
  file: ReviewFile;
  lines: DiffFile | undefined;
  compareWith: string;
  checkout: string;
  /** The commit of the branch's side, for a committed file outside the checkout: Compare reads it there by its path from the top. */
  topAt?: string;
  /** Whether the file is marked viewed, and whether it changed since; undefined where nothing is marked. */
  viewed?: "viewed" | "changed" | "unviewed";
  onViewed?: (f: DiffFile, on: boolean) => void;
  undo?: (path: string, h: Hunk) => void;
  /** Its place in the review, by which the keys find it. */
  index: number;
  /** Its lines are drawn when it comes near; until then, room for them. */
  later?: boolean;
  /** A large file's lines are folded until asked for, by this. */
  onShow?: (index: number) => void;
}) {
  const open = useOpen();
  const { file: rf, lines: f } = p;
  const commenting = !!p.undo;
  const hunks = useMemo(() => (f ? hunksOf(f) : []), [f]);
  // The hunk that starts at each line, by the gaps before it: counted once,
  // not again at each hunk, which was slow on a diff of thousands of lines.
  const hunkAt = useMemo(() => {
    const at = new Map<number, number>();
    let gaps = 0;
    f?.lines.forEach((l, i) => {
      if (!l) gaps++;
      else if (i === 0 || f.lines[i - 1] === null) at.set(i, gaps);
    });
    return at;
  }, [f]);
  return (
    <section data-file={p.index}>
      <div class="diff-hunk diff-file-head" tabIndex={-1} data-review-file={rf.path}>
        <span class="grow">{rf.from ? `${visible(rf.from)} → ${visible(rf.path)}` : visible(rf.path)}</span>
        <span class="muted diff-file-stat">{fileStatText(rf)}</span>
        {p.viewed === "changed" && <span class="review-changed">Changed since viewed</span>}
        {p.viewed && f && <Checkbox label="Viewed" name={`${visible(rf.path)} viewed`} checked={p.viewed === "viewed"} onChange={(on) => p.onViewed?.(f, on)} />}
      </div>
      {(rf.cut || rf.generated) && (
        <div class="review-cut">
          <span class="muted">{rf.generated ? "Generated file, not shown." : "Too large to show here."}</span>
          {rf.rel ? (
            <Button small variant="link" onClick={() => open({ kind: "compareRef", path: rf.rel!, checkout: p.checkout, ref: p.compareWith })}>
              Open it in Compare
            </Button>
          ) : (
            // Outside the checkout, only committed versions are read, by the path from the top.
            p.topAt && (
              <Button small variant="link" onClick={() => open({ kind: "compareRef", path: rf.path, checkout: p.checkout, ref: p.compareWith, topAt: p.topAt })}>
                Open it in Compare
              </Button>
            )
          )}
        </div>
      )}
      {p.viewed !== "viewed" && noLinesText(rf) && <div class="review-cut muted">{noLinesText(rf)}</div>}
      {f && p.viewed !== "viewed" && p.later && f.lines.length > foldFrom && (
        <div class="review-cut">
          <span class="muted">A large file: {f.lines.length.toLocaleString("en")} lines.</span>
          <Button small variant="link" label={`Show the lines of ${visible(rf.path)}`} onClick={() => p.onShow?.(p.index)}>
            Show its lines
          </Button>
        </div>
      )}
      {f && p.viewed !== "viewed" && p.later && f.lines.length <= foldFrom && <div class="review-later" data-later={p.index} style={{ height: `${f.lines.length * 1.5}em` }} />}
      {f &&
        p.viewed !== "viewed" &&
        !p.later &&
        f.lines.map((l, i) => {
          if (!l) return <div class="branch-gap" key={i} />;
          // A hunk starts here: the line after a gap, or the first.
          const n = hunkAt.get(i);
          const hunk = n === undefined ? undefined : hunks[n];
          const at: DiffLineAt = { path: f.path, side: l.sign === "-" ? "old" : "new", line: l.line, text: l.text };
          return (
            <Fragment key={i}>
              {hunk && p.undo && (
                <div class="branch-hunk-bar">
                  <Button small variant="link" label={`Undo this change to ${visible(rf.path)}, ${where(hunk)}...`} onClick={() => p.undo!(rf.path, hunk)}>
                    Undo this change...
                  </Button>
                </div>
              )}
              <div class={`branch-line${l.sign === "+" ? " is-added" : l.sign === "-" ? " is-removed" : ""}`} data-hunk={i === 0 || f.lines[i - 1] === null ? "" : undefined} data-i={i} tabIndex={-1}>
                {/* One Tab stop for each change: the arrow keys go between its lines. */}
                {commenting ? <LineNumber at={at} tabbable={i === 0 || f.lines[i - 1] === null} /> : <span class="diff-num">{l.line}</span>}
                <span class="diff-sign">{l.sign === "-" ? "−" : l.sign}</span>
                <span class="diff-text">{l.text}</span>
              </div>
              {commenting && <LineComments at={at} />}
            </Fragment>
          );
        })}
    </section>
  );
});

/** Where the focus is against el: inside it, or before or after it in the page. */
/** A line takes the focus on its number, which comments, where it has one. */
const focusLine = (line: Element | undefined) => {
  const el = (line?.querySelector<HTMLElement>("button.is-commentable") ?? line) as HTMLElement | undefined;
  el?.focus();
  el?.scrollIntoView?.({ block: "nearest" });
};

/** What the keys need of a long review, whose files' lines are not all drawn. */
interface Moves {
  changes: readonly ChangeAt[];
  comments: Commenting;
  /** Draws a file's lines, then focuses the line once they are there. */
  reach(at: ChangeAt): void;
}

/** Where the focus is, as a change's place: on a file's name, before its lines. */
function focusAt(target: Element): ChangeAt {
  const file = Number(target.closest<HTMLElement>("section[data-file]")?.dataset.file ?? -1);
  const line = target.closest<HTMLElement>(".branch-line")?.dataset.i;
  return { file, line: line === undefined ? -1 : Number(line) };
}

/** A file's line, if it is drawn. */
const drawnLine = (rows: Element, at: ChangeAt) => rows.querySelector<HTMLElement>(`section[data-file="${at.file}"] .branch-line[data-i="${at.line}"]`) ?? undefined;

/** The diff's keys, from anywhere in it but a field being typed in. */
function moveInDiff(e: KeyboardEvent, moves: Moves) {
  const target = e.target as HTMLElement;
  if (target.closest("textarea, input, select")) return;
  const rows = e.currentTarget as HTMLElement;
  // Alt+Shift with Up or Down: the previous or next comment.
  if (e.altKey && e.shiftKey && !e.ctrlKey && !e.metaKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
    e.preventDefault();
    return stepComment(moves.comments, rows.closest(".diff") ?? rows, e.key === "ArrowDown" ? 1 : -1);
  }
  const line = target.closest(".branch-line");
  const move = diffMove(e, isMac(), !!line);
  if (!move) return;
  e.preventDefault();
  if (move.to === "line") {
    const lines = [...(line!.closest("section")?.querySelectorAll(".branch-line") ?? [])];
    return focusLine(lines[lines.indexOf(line!) + move.step]);
  }
  if (move.to === "change") {
    // Counted from the files' lines, drawn or not.
    const i = stepChange(moves.changes, focusAt(target), move.step);
    const to = moves.changes[i];
    const name = to && rows.querySelector(`section[data-file="${to.file}"] [data-review-file]`)?.getAttribute("data-review-file");
    announce(landedText("change", i, move.step, moves.changes.length, visible(name ?? "")));
    if (to) moves.reach(to);
    return;
  }
  const targets = [...rows.querySelectorAll<HTMLElement>(".diff-file-head")];
  const to = stepFrom(targets, focusAgainst, move.step);
  announce(landedText(move.to, to ? targets.indexOf(to) : -1, move.step, targets.length, visible(to?.closest("section")?.querySelector("[data-review-file]")?.getAttribute("data-review-file") ?? "")));
  if (to) {
    to.focus();
    to.scrollIntoView?.({ block: "start" });
  }
}

/** Where the device keeps whether the review hides changes of whitespace alone. */
export const ignoreSpaceKey = "flockdeck.review.ignoreSpace";

/** What hiding whitespace leaves out and turns off. */
export const ignoreSpaceText = "Files changed only in whitespace are not listed. Turn off Hide whitespace changes to undo a change or comment on a line.";

/** The branch against what it merges into. */
export function BranchDiff({ checkout }: { checkout: string }) {
  const app = useApp();
  useEffect(() => app.statusNow(), []);
  const { projectId, width } = useAppPick("panes", "projectId", "conn", "width");
  // Hiding whitespace is the reader's choice, kept for every review on this device.
  const [ignoreSpace, setIgnoreSpace] = useState(() => app.storage.getItem(ignoreSpaceKey) === "1");
  const hideSpace = (on: boolean) => {
    setIgnoreSpace(on);
    if (on) app.storage.setItem(ignoreSpaceKey, "1");
    else app.storage.removeItem(ignoreSpaceKey);
  };
  const { value: merge, error } = useMerge(checkout, { ignoreSpace });
  const key = viewedKey(projectId ?? "", checkout);
  const [marks, setMarks] = useState(() => ({ key, marks: readViewed(app.storage, key) }));
  const [said, setSaid] = useState("");
  // Another checkout's diff reads its own marks.
  const viewed = marks.key === key ? marks.marks : readViewed(app.storage, key);
  const paired = useMemo(() => pairFiles(merge?.diffFiles ?? [], branchFiles(merge?.diff ?? "")), [merge?.diffFiles, merge?.diff]);
  const files = useMemo(() => paired.filter((f): f is DiffFile => !!f), [paired]);
  const uncommitted = useMemo(() => pairFiles(merge?.uncommittedFiles ?? [], branchFiles(merge?.uncommitted ?? "")), [merge?.uncommittedFiles, merge?.uncommitted]);
  const mark = useCurrent((f: DiffFile, on: boolean) => {
    const r = setViewed(app.storage, key, viewed, f, on);
    setMarks({ key, marks: r.marks });
    // Read out when the user marks a file, not each time the diff changes.
    setSaid(viewedText(r.marks, files));
    if (!r.saved) app.say("This device's storage is full, so the viewed marks last only until the page is closed.");
  });
  // The same functions each render, so that a file's view is drawn again only when it changes.
  const [onViewed] = useState(() => (f: DiffFile, on: boolean) => mark.current(f, on));
  const undoLatest = useCurrent((path: string, hunk: Hunk) => merge && askUndoHunk(app, projectId!, checkout, merge, path, hunk));
  const [undoHunk] = useState(() => (path: string, hunk: Hunk) => void undoLatest.current(path, hunk));
  const lines = useMemo(
    () => files.flatMap((f) => f.lines.flatMap((l): DiffLineAt[] => (l ? [{ path: f.path, side: l.sign === "-" ? "old" : "new", line: l.line, text: l.text }] : []))),
    [files],
  );
  // Comments on files gone from a full list of the branch's changes are outdated; one cut short shows only some.
  const revealFile = useRef<(path: string) => void>(undefined);
  const commenting = useCommenting(checkout, lines, { whole: !merge?.diffCut, reveal: (path) => revealFile.current?.(path) });
  const rows = useRef<HTMLDivElement>(null);
  // A long review draws the files' lines as they come near, from the top:
  // the branch's files, then those not committed yet. A large file's are
  // drawn only when asked for.
  const both = useMemo(() => [...paired, ...uncommitted], [paired, uncommitted]);
  const sizes = useMemo(() => [...linesOf(paired, (f) => isViewed(viewed, f)), ...linesOf(uncommitted, () => false)], [paired, uncommitted, viewed]);
  const later = drawsLater(sizes);
  const [drawn, setDrawn] = useState<{ of: typeof both; upTo: number; also: ReadonlySet<number>; all: boolean }>();
  const shown = drawn?.of === both ? drawn : { of: both, upTo: drawnFirst(sizes), also: new Set<number>(), all: false };
  const folded = (i: number) => (sizes[i] ?? 0) > foldFrom;
  const isLater = (i: number) => (folded(i) ? !shown.also.has(i) : later && !shown.all && i >= shown.upTo && !shown.also.has(i));
  const draw = (i: number | "all") =>
    setDrawn((was) => {
      const now = was?.of === both ? was : shown;
      if (i === "all") return now.all ? now : { ...now, all: true };
      return (i < now.upTo && !folded(i)) || now.also.has(i) ? now : { ...now, also: new Set(now.also).add(i) };
    });
  const drawLatest = useCurrent(draw);
  const [onShow] = useState(() => (i: number) => drawLatest.current(i));
  revealFile.current = (path) => {
    const i = paired.findIndex((f) => f?.path === path);
    if (i >= 0) draw(i);
  };
  // Read again what changed since it was viewed, one file after another.
  const changedSince = paired.flatMap((f, i) => (f && changedSinceViewed(viewed, f) ? [i] : []));
  const [lastChanged, setLastChanged] = useState(-1);
  const nextChanged = () => {
    const i = changedSince.find((x) => x > lastChanged) ?? changedSince[0]!;
    setLastChanged(i);
    draw(i);
    // Its Viewed box, to mark it again once read; there once it is drawn.
    requestAnimationFrame(() => {
      const head = rows.current?.querySelector<HTMLElement>(`section[data-file="${i}"] .diff-file-head`);
      head?.scrollIntoView({ block: "start" });
      head?.querySelector<HTMLElement>("input")?.focus();
    });
  };
  // In both lists: the branch's files, then those not committed yet, which are all drawn.
  const changes = useMemo(() => changesOf(both), [both]);
  const reaching = useRef<ChangeAt>(undefined);
  const [moves] = useState<{ current: Moves }>(() => ({ current: undefined as never }));
  moves.current = {
    changes,
    comments: commenting,
    reach: (at) => {
      const line = rows.current && drawnLine(rows.current, at);
      if (line) return focusLine(line);
      reaching.current = at;
      draw(at.file);
    },
  };
  useLayoutEffect(() => {
    const at = reaching.current;
    const line = at && rows.current && drawnLine(rows.current, at);
    if (line) {
      reaching.current = undefined;
      focusLine(line);
    }
  });
  // A file's lines are drawn as it comes within drawMargin of the diff's view.
  const near = useRef<IntersectionObserver>(undefined);
  useEffect(() => {
    if (!later || shown.all || typeof IntersectionObserver === "undefined" || !rows.current) return;
    const seen = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) draw(Number((e.target as HTMLElement).dataset.later));
      },
      { root: rows.current, rootMargin: `${drawMargin}px 0px` },
    );
    near.current = seen;
    // The files waiting now were put in the page before there was an observer.
    for (const el of rows.current.querySelectorAll("[data-later]")) seen.observe(el);
    return () => {
      seen.disconnect();
      near.current = undefined;
    };
  }, [later, shown.all, both, !!merge]);
  useLayoutEffect(() => {
    for (const el of rows.current?.querySelectorAll("[data-later]") ?? []) near.current?.observe(el);
  });
  // The page's find reads only what is drawn: asked for, the whole review is.
  useEffect(() => {
    if (!later) return;
    const find = (e: KeyboardEvent) => (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "f" && draw("all");
    addEventListener("keydown", find, true);
    return () => removeEventListener("keydown", find, true);
  }, [later, paired]);
  // Opened to review: the first change takes the focus, else the diff.
  // Opened at a file, as from the branch's summary, that file's name does.
  const focusing = useAppPick("focusReview").focusReview === checkout;
  useEffect(() => {
    if (!focusing || !merge || !rows.current) return;
    const file = app.state.focusReviewFile;
    app.store.set({ focusReview: undefined, focusReviewFile: undefined });
    const head = file ? [...rows.current.querySelectorAll<HTMLElement>("[data-review-file]")].find((e) => e.dataset.reviewFile === file) : undefined;
    head?.scrollIntoView?.({ block: "start" });
    (head ?? rows.current.querySelector<HTMLElement>('[tabindex="0"]') ?? rows.current).focus();
  }, [focusing, !!merge]);
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  if (!merge) return error ? <div class="page"><ErrorText>{error}</ErrorText></div> : <Loading text="Opening..." />;
  return (
    <CommentsProvider value={commenting}>
      <div class="diff">
        {/* The phone shows this diff on its Review, under the checks. */}
        {!app.paneShown("review") && width !== "phone" && (
          <div class="crumbs">
            <span class="grow" />
            <Button small variant="link" onClick={() => app.showReview(checkout)}>
              Show checks
            </Button>
          </div>
        )}
        <CommentsBar />
        <Announce text={said} />
        <div class="review-space">
          <Checkbox label="Hide whitespace changes" checked={ignoreSpace} onChange={hideSpace} />
          {/* Its hunks are not the branch's own, so none is undone or commented on from them. */}
          {ignoreSpace && <span class="muted">{ignoreSpaceText}</span>}
        </div>
        {files.length > 1 && (
          <div class="review-viewed muted">
            {viewedText(viewed, files)}
            {changedSince.length > 0 && (
              <Button small variant="link" hint="Shows the next file changed since you viewed it" onClick={nextChanged}>
                Next changed
              </Button>
            )}
          </div>
        )}
        <div class="diff-rows" ref={rows} tabIndex={-1} onKeyDown={(e) => moveInDiff(e, moves.current)}>
          {selfMerge(merge) ? (
            <SelfMerge into={merge.into} />
          ) : (
            merge.diffFiles.length === 0 &&
            // The agent may have work in its worktree that it has not committed.
            (merge.uncommittedFiles.length > 0 || merge.uncommittedHidden ? (
              <Placeholder>No commits differ from {visible(merge.into)} yet.</Placeholder>
            ) : (
              <Placeholder>No differences from {visible(merge.into)}</Placeholder>
            ))
          )}
          {!selfMerge(merge) &&
            merge.diffFiles.map((rf, i) => {
              const f = paired[i];
              return (
                <ReviewFileView
                  key={rf.path}
                  index={i}
                  later={isLater(i)}
                  file={rf}
                  lines={f}
                  compareWith={merge.intoCommit}
                  checkout={checkout}
                  topAt={merge.commit}
                  viewed={f ? (isViewed(viewed, f) ? "viewed" : changedSinceViewed(viewed, f) ? "changed" : "unviewed") : undefined}
                  onViewed={onViewed}
                  undo={app.whyReadOnly || ignoreSpace ? undefined : undoHunk}
                  onShow={onShow}
                />
              );
            })}
          {merge.diffCut && <Placeholder>Only the first {MaxReviewFiles} files are listed.</Placeholder>}
          {merge.uncommittedHidden && (
            <>
              <h3 class="review-group">Not committed yet</h3>
              {/* It names the setting, which the repository's config holds. */}
              <Placeholder>{visible(merge.uncommittedHidden)}</Placeholder>
            </>
          )}
          {merge.uncommittedFiles.length > 0 && (
            <>
              {/* The agent's work in progress: shown, but neither undone nor commented on, as it may change any moment. */}
              <h3 class="review-group">Not committed yet</h3>
              {merge.uncommittedFiles.map((rf, i) => (
                <ReviewFileView key={rf.path} index={paired.length + i} later={isLater(paired.length + i)} onShow={onShow} file={rf} lines={uncommitted[i]} compareWith={merge.commit} checkout={checkout} />
              ))}
              {merge.uncommittedCut && <Placeholder>Only the first {MaxReviewFiles} files are listed.</Placeholder>}
            </>
          )}
        </div>
      </div>
    </CommentsProvider>
  );
}

/** Review of the branch others merge into: there is nothing to merge, and this is where work to review comes from. */
export const selfMergeText = (into: string) =>
  `This is ${into}, the branch work is merged into, so there is nothing to merge. Start a session in a new worktree, and its branch is reviewed and merged here.`;

/** Review of the branch work is merged into: what is reviewed here, and the way to some. */
function SelfMerge(p: { into: string }) {
  const app = useApp();
  return <Placeholder action={app.watchOnly ? undefined : { label: "New session", run: () => app.open({ kind: "newSession" }) }}>{selfMergeText(visible(p.into))}</Placeholder>;
}

export function MergeTab({ checkout }: { checkout: string }) {
  const remote = useContext(RemoteContext);
  const app = useApp();
  useAppPick("conn");
  const { value: merge, error } = useMerge(checkout);
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  if (!merge) return error ? <div class="page"><ErrorText>{error}</ErrorText></div> : <Loading text="Opening..." />;
  if (selfMerge(merge)) return <SelfMerge into={merge.into} />;
  return (
    <div class="page">
      <h2 class="page-title">
        Merge {visible(merge.branch) || "HEAD"} into {visible(merge.into) || "HEAD"}
      </h2>
      <dl class="merge-facts">
        <dt>Commits</dt>
        <dd>{merge.commits}</dd>
        <dt>Files</dt>
        <dd>
          {merge.files}, +{merge.added} −{merge.removed}
        </dd>
        <dt>Confirmed by</dt>
        <dd>you, at {remote ? "this device" : "this machine"}</dd>
      </dl>
      <MergeCommits checkout={checkout} commit={merge.commit} />
      <p class="muted">You confirm the exact commit before it merges. {isMac() ? "Cmd+Enter" : "Ctrl+Enter"} opens the confirmation.</p>
      {/* Where Merge... in a session's menu leads: the merge itself is here too. */}
      <MergeCard checkout={checkout} mergeKey />
    </div>
  );
}

/** The commits a merge takes in, once the branch read is of the commit the merge shows. */
function MergeCommits({ checkout, commit }: { checkout: string; commit: string }) {
  const { value: s } = useBranchSummary(checkout);
  if (!s || s.commit !== commit || s.total === 0) return null;
  return (
    <section class="merge-commits" aria-label="Commits to merge">
      <h3 class="review-heading">Commits to merge</h3>
      <CommitList summary={s} />
    </section>
  );
}
