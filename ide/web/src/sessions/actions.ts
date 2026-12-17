// The session menu and its dialogs, and attaching an image to a running session.
import { sessionClashes } from "../trees/clashes.ts";
import { MaxImageSize, type Session } from "../../../proto/ts/proto.ts";
import type { MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { readAll, writeAll } from "../net/transport.ts";
import { saveToBrowser } from "../files/download.ts";
import { askText, endable, imageError, imageTypes, queueHelps, termSize, uploadName } from "./model.ts";
import { hostHas } from "../app/hostcaps.ts";
import { nameList, plural } from "../app/text.ts";
import { sameCheckout, severalRepos } from "../repos/repos.ts";
import { isScratch } from "../scratch/model.ts";
import { startOrAsk } from "./memory.ts";
import { announce } from "../app/spoken.ts";

export function restart(app: Controller, s: Session): void {
  const run = async () => {
    await app.transport.call("sessions.restart", { id: s.id });
    await app.loadSessions();
  };
  // An idle session restarts at once.
  if (s.state !== "working" && s.state !== "waiting") return void app.attempt(run);
  app.store.set({
    dialog: {
      kind: "confirm",
      title: `Restart "${s.name}"?`,
      text: restartText(s),
      action: "Restart",
      busy: "Restarting...",
      run,
    },
  });
}

/** What restarting a session that is busy loses. */
export const restartText = (s: Pick<Session, "state">) =>
  s.state === "waiting"
    ? "Claude is waiting for your answer. The question goes unanswered and the current turn will be lost. The conversation resumes."
    : "Claude is working. The current turn will be lost. The conversation resumes.";

/** Why the session has no process to work with, or undefined. */
export const whyNoEnd = (s: Session): string | undefined => (s.state === "exited" ? "Claude has exited" : undefined);

/** What ending a session is called: one whose Claude has exited only leaves the list. */
export const endLabel = (s: Pick<Session, "state">): string => (s.state === "exited" ? "Remove from list..." : "End session...");

/**
 * The prompts queued for sessions that ending them drops, as the question
 * asked before it says them, or "": the host does not keep them.
 */
export function queuedLost(list: readonly Pick<Session, "name" | "queued">[]): string {
  const queued = list.filter((s) => s.queued);
  if (queued.length === 0) return "";
  if (list.length === 1) return " Its queued prompt is not sent.";
  return ` The ${queued.length === 1 ? "prompt" : "prompts"} queued for ${nameList(queued.map((s) => s.name), 8)} ${queued.length === 1 ? "is" : "are"} not sent.`;
}

export function end(app: Controller, s: Session): void {
  // One whose Claude has exited has no process: it only leaves the list.
  const gone = s.state === "exited";
  app.store.set({
    dialog: {
      kind: "confirm",
      title: gone ? `Remove "${s.name}" from the list?` : `End "${s.name}"?`,
      text: `${gone ? "Claude has exited." : "The process stops and a running turn is lost."} Its conversation can be resumed from Earlier.${queuedLost([s])}`,
      action: gone ? "Remove" : "End session",
      busy: "Ending...",
      danger: !gone,
      run: async () => {
        await app.transport.call("sessions.end", { id: s.id });
      },
    },
  });
}

/**
 * Ends the sessions whose turn has ended, after one confirmation that names
 * them. Those that could not be ended are named after.
 */
export function endFinished(app: Controller, list: readonly Session[]): void {
  const ending = endable(list);
  if (ending.length === 0) return;
  const exited = ending.filter((s) => s.state === "exited").length;
  const gone = exited === 0 ? "" : exited === ending.length ? " Claude has already exited in each, so each only leaves the list." : ` Claude has already exited in ${exited} of them, which only leave the list.`;
  endAll(app, ending, `End ${plural(ending.length, "finished session")}?`, `Each process stops and the session leaves the list.${gone} Its conversation can be resumed from Earlier.`);
}

/** Ends helpers that answered and still run, after one confirmation, which frees their places. */
export function endHelpers(app: Controller, list: readonly Session[]): void {
  if (list.length > 0) endAll(app, list, `End ${plural(list.length, "finished helper")}?`, "Each process stops, which frees its place for another helper. Its branch and its answer stay.");
}

/** Ends the sessions still running in a folder, as once its branch is merged, after one confirmation. */
export function endInFolder(app: Controller, list: readonly Session[]): void {
  if (list.length === 1) return end(app, list[0]!);
  if (list.length > 1) endAll(app, list, `End ${plural(list.length, "session")} in this folder?`, "Each process stops and a running turn is lost. Its conversation can be resumed from Earlier.");
}

/** Ends ending after one confirmation that names them, then names those that could not be ended. */
function endAll(app: Controller, ending: readonly Session[], title: string, text: string): void {
  app.store.set({
    dialog: {
      kind: "confirm",
      title,
      text: `${nameList(ending.map((s) => s.name), 8)}. ${text}${queuedLost(ending)}`,
      action: "End sessions",
      busy: "Ending...",
      danger: true,
      run: async () => {
        const done = await Promise.allSettled(ending.map((s) => app.transport.call("sessions.end", { id: s.id })));
        const kept = ending.filter((_, i) => done[i]!.status === "rejected").map((s) => s.name);
        if (kept.length) app.say(`${nameList(kept, 8)} could not be ended. Try again from the session's menu.`);
      },
    },
  });
}

export function rename(app: Controller, s: Session): void {
  app.store.set({
    dialog: {
      kind: "rename",
      title: "Rename session",
      value: s.name,
      run: async (name) => {
        await app.transport.call("sessions.rename", { id: s.id, name });
        await app.loadSessions();
      },
    },
  });
}

/**
 * Queues the prompt the host types into the session once Claude waits at its
 * prompt, in place of one queued before. Empty text takes it away.
 */
export function queuePrompt(app: Controller, s: Session, text: string): Promise<boolean> {
  return app.attempt(async () => {
    await app.transport.call("sessions.queue", { id: s.id, text, ...saw(app, s) });
    await app.loadSessions();
  });
}

/**
 * The queued prompt this window saw, sent with a change to it, so that the
 * host refuses the change if another device queued or the prompt was sent
 * meanwhile. A host before it knew of this has none.
 */
const saw = (app: Controller, s: Pick<Session, "queued">): { was?: string } => (hostHas(app, "queueWas") ? { was: s.queued ?? "" } : {});

/**
 * Gives the session text to act on: queued after any prompt queued already,
 * so the host types it once Claude waits at its prompt, which is at once if
 * it waits there now, and never into a question. Returns what to tell the
 * person.
 */
export async function queueAfter(app: Controller, s: Pick<Session, "id" | "name" | "queued" | "state">, text: string): Promise<string> {
  await app.transport.call("sessions.queue", { id: s.id, text: askText(s.queued, text), ...saw(app, s) });
  await app.loadSessions();
  return queueHelps(s) ? `Queued for ${s.name}, to send once it waits at its prompt.` : `Sent to ${s.name}.`;
}

/** Pins the session to the top of the lists on every device, or unpins it. */
export function pin(app: Controller, s: Session): void {
  void app.attempt(async () => {
    await app.transport.call("sessions.pin", { id: s.id, pinned: !s.pinned });
    await app.loadSessions();
  });
}

/** Saves a conversation as a Markdown file: what you and Claude said, and the tools Claude used. */
export function exportTranscript(app: Controller, projectId: string, conversationId: string): Promise<boolean> {
  return app.attempt(async () => {
    const r = await app.transport.call("sessions.transcript", { projectId, conversationId });
    saveToBrowser(r.name, await readAll(app.transport.stream(r.stream), r.size));
  });
}

/** Opens an earlier conversation in a tab to read, without resuming it. */
export function readConversation(app: Pick<Controller, "open">, projectId: string, c: { conversationId: string; title: string }, find?: string): void {
  app.open({ kind: "conversation", projectId, conversationId: c.conversationId, title: c.title, ...(find && { find }) });
}

/** Opens an earlier conversation, or with fork a new session on a copy of it, then opens the session with open. */
export async function resume(app: Controller, projectId: string, conversationId: string, fork = false, open = (id: string) => app.openSession(id)): Promise<void> {
  await app.attempt(() => resumeOrThrow(app, projectId, conversationId, fork, open));
}

/** resume, for a view that shows its own failure: it throws what went wrong. */
export async function resumeOrThrow(app: Controller, projectId: string, conversationId: string, fork: boolean, open: (id: string) => void): Promise<void> {
  await startOrAsk(app, async (startAnyway) => {
    const s = await app.transport.call("sessions.resume", { projectId, conversationId, fork: fork || undefined, startAnyway, ...termSize });
    app.keepSession(s);
    await app.loadSessions();
    open(s.id);
  });
}

/** Uploads an image and returns where the host put it. */
export async function upload(app: Controller, projectId: string, file: File, sessionId?: string): Promise<string> {
  const bad = imageError(file, MaxImageSize);
  if (bad) throw new Error(bad);
  const bytes = new Uint8Array(await file.arrayBuffer());
  const r = await app.transport.call("sessions.attachImage", { projectId, sessionId, name: uploadName(file), size: bytes.length });
  await writeAll(app.transport.stream(r.stream), bytes);
  return r.path;
}

/** Why an image cannot be attached to the session now, or undefined. */
export const whyNoAttach = (s: Session): string | undefined =>
  whyNoEnd(s) ?? (!s.termId ? (s.resuming ? "The session is starting again" : "The session is not running") : undefined);

/** Why Interrupt would do nothing now, or undefined: Esc stops a turn or answers a prompt, and an idle Claude has neither. */
export const whyNoInterrupt = (s: Session): string | undefined =>
  whyNoAttach(s) ?? (s.state === "idle" || s.state === "finished" ? "Claude is not working" : undefined);

/** The path is pasted into the terminal's input, not sent. */
export async function attachToSession(app: Controller, s: Session, file: File): Promise<void> {
  await app.attempt(async () => {
    // The file picker can stay open while the session restarts or stops.
    const now = () => app.state.sessions?.find((x) => x.id === s.id) ?? s;
    const before = whyNoAttach(now());
    if (before) throw new Error(`${before}. Resume it, then attach the image.`);
    const path = await upload(app, s.projectId, file, s.id);
    const termId = now().termId;
    if (!termId) throw new Error(`The session stopped. The image is at ${path}.`);
    await app.transport.call("term.input", { id: termId, data: /\s/.test(path) ? `"${path}" ` : `${path} ` });
    // The path shows only in the terminal, away from the button pressed.
    announce(`${file.name} attached: its path is in Claude's prompt`);
  });
}

/**
 * Sends Escape to the session's terminal, which stops Claude's turn or
 * closes its menu. A touch screen has no Esc key, and on the desk the
 * terminal may not have the focus.
 */
export async function sendEscape(app: Controller, s: Session): Promise<void> {
  await app.attempt(async () => {
    const termId = (app.state.sessions?.find((x) => x.id === s.id) ?? s).termId;
    if (!termId) throw new Error("The session is not running.");
    await app.transport.call("term.input", { id: termId, data: "\x1b" });
  });
}

/** Opens the system file picker for images to attach, sent in the order picked. */
function pickImages(app: Controller, s: Session): void {
  const input = document.createElement("input");
  input.type = "file";
  input.multiple = true;
  input.accept = imageTypes.join();
  input.onchange = async () => {
    for (const f of [...(input.files ?? [])]) await attachToSession(app, s, f);
  };
  input.click();
}

/** Whether s works in a worktree of its own, whose branch can be reviewed and merged. */
export function onOwnBranch(app: Pick<Controller, "state">, s: Pick<Session, "projectId" | "checkout">): boolean {
  const root = app.state.projects?.find((p) => p.id === s.projectId)?.root ?? "";
  return !!s.checkout && !isScratch(s.checkout) && !sameCheckout(s.checkout, "", root);
}

/**
 * Whether s works in the project folder of the open project, and that folder
 * is one repository, whose branch and uncommitted work can be reviewed. A
 * folder of repositories is not one itself.
 */
function inOneRepo(app: Pick<Controller, "state">, s: Pick<Session, "projectId" | "checkout">): boolean {
  const st = app.state;
  return !isScratch(s.checkout) && s.projectId === st.projectId && typeof st.status === "object" && !severalRepos(st.repos);
}

export function sessionMenu(app: Controller, s: Session): MenuItem[] {
  const disabled = app.readOnly;
  const exited = s.state === "exited";
  return [
    { label: "Rename...", run: () => rename(app, s), disabled, owner: true },
    // "session", as a session tab's menu also has Pin tab.
    { label: s.pinned ? "Unpin session" : "Pin session to top", run: () => pin(app, s), disabled, owner: true },
    { label: exited ? "Resume" : "Restart", run: () => restart(app, s), disabled, owner: true },
    { label: "Session info", run: () => app.open({ kind: "sessionInfo", sessionId: s.id }) },
    { label: "What it did on its branch", run: () => app.open({ kind: "branchSummary", sessionId: s.id }) },
    // The last steps for work on its own branch, without the summary in between.
    ...(onOwnBranch(app, s)
      ? [
          { label: "Review its branch", run: () => app.reviewSession(s.id), owner: true },
          { label: "Merge its branch...", run: () => app.toSessionFolder(s, () => app.open({ kind: "merge", checkout: s.checkout })), owner: true },
        ]
      : inOneRepo(app, s)
        ? [{ label: "Review its changes", run: () => app.reviewSession(s.id), owner: true }]
        : []),
    // Opens the form in the session's header, which a queued prompt is typed in.
    { label: "Queue prompt...", run: () => (app.openSession(s.id), app.store.set({ queueing: s.id })), disabled, owner: true },
    { label: "Interrupt", run: () => void sendEscape(app, s), disabled: disabled || !!whyNoInterrupt(s), owner: true },
    { label: "Attach images...", run: () => pickImages(app, s), disabled: disabled || !!whyNoAttach(s), owner: true },
    { label: "Export transcript", run: () => void exportTranscript(app, s.projectId, s.conversationId), disabled, owner: true },
    { label: "Find in terminal", run: () => (app.openSession(s.id), app.store.set({ command: { chip: "Everything", find: true } })) },
    // The keyboard's way to the Worktrees page the row's mark opens.
    ...(sessionClashes(app.forecast.store.get(), s).length ? [{ label: "Show the conflict forecast", run: () => app.open({ kind: "trees" }) }] : []),
    { label: endLabel(s), run: () => end(app, s), disabled, separated: true, danger: true, owner: true },
  ];
}
