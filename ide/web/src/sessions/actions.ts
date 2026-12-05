// The session menu (x-menu-session) and its dialogs (x-end, x-restart-s,
// x-rename), and attaching an image to a running session.
import { MaxImageSize, type Session } from "../../../proto/ts/proto.ts";
import type { MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { writeAll } from "../net/transport.ts";
import { imageError } from "./model.ts";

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
      text: "Claude is working. The current turn will be lost. The conversation resumes.",
      action: "Restart",
      busy: "Restarting...",
      run,
    },
  });
}

export function end(app: Controller, s: Session): void {
  app.store.set({
    dialog: {
      kind: "confirm",
      title: `End "${s.name}"?`,
      text: "The process stops and the running turn is lost. The conversation can be resumed.",
      action: "End session",
      busy: "Ending...",
      danger: true,
      run: async () => {
        await app.transport.call("sessions.end", { id: s.id });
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

export async function resume(app: Controller, projectId: string, conversationId: string): Promise<void> {
  await app.attempt(async () => {
    const s = await app.transport.call("sessions.resume", { projectId, conversationId, cols: 80, rows: 24 });
    await app.loadSessions();
    app.openSession(s.id);
  });
}

/** Uploads an image and returns where the host put it. */
export async function upload(app: Controller, projectId: string, file: File, sessionId?: string): Promise<string> {
  const bad = imageError(file, MaxImageSize);
  if (bad) throw new Error(bad);
  const bytes = new Uint8Array(await file.arrayBuffer());
  const r = await app.transport.call("sessions.attachImage", { projectId, sessionId, name: file.name, size: bytes.length });
  await writeAll(app.transport.stream(r.stream), bytes);
  return r.path;
}

/** The path is pasted into the terminal's input, not sent. */
export async function attachToSession(app: Controller, s: Session, file: File): Promise<void> {
  await app.attempt(async () => {
    const path = await upload(app, s.projectId, file, s.id);
    if (s.termId) await app.transport.call("term.input", { id: s.termId, data: /\s/.test(path) ? `"${path}" ` : `${path} ` });
  });
}

/** Opens the system file picker for an image to attach. */
function pickImage(app: Controller, s: Session): void {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "image/png,image/jpeg,image/gif,image/webp";
  input.onchange = () => input.files?.[0] && void attachToSession(app, s, input.files[0]);
  input.click();
}

export function sessionMenu(app: Controller, s: Session): MenuItem[] {
  const disabled = app.readOnly;
  const exited = s.state === "exited";
  return [
    { label: "Rename...", run: () => rename(app, s), disabled },
    { label: exited ? "Resume" : "Restart (resumes)", run: () => restart(app, s), disabled },
    { label: "Session info", run: () => app.open({ kind: "sessionInfo", sessionId: s.id }) },
    { label: "Attach image...", run: () => pickImage(app, s), disabled: disabled || exited },
    { label: "Find in terminal", run: () => (app.openSession(s.id), app.store.set({ command: { chip: "Everything", find: true } })) },
    { label: "End session...", run: () => end(app, s), disabled: disabled || exited, separated: true, danger: true },
  ];
}
