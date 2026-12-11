// Changing the files of a checkout a session is running in: the change is
// confirmed once, and a second time while a session runs there, read again
// when the first is confirmed so one started meanwhile still counts.
import type { Session } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";

/** The sessions of projectId running in checkout. */
export const runningIn = (sessions: Session[], projectId: string, checkout: string) =>
  sessions.filter((s) => s.projectId === projectId && s.state !== "exited" && s.checkout === checkout);

/** "Moves is" or "2 sessions are". */
const whoIs = (running: Session[]) => (running.length === 1 ? `${running[0]!.name} is` : `${running.length} sessions are`);

export interface RunningConfirm {
  projectId: string;
  checkout: string;
  title: string;
  text: string;
  action: string;
  busy: string;
  danger?: boolean;
  /** The second dialog, given who is running: "Moves is". */
  whileRunning: (whoIs: string) => { title: string; text: string; action: string };
  run: () => Promise<void>;
}

export function confirmWhileRunning(app: Controller, c: RunningConfirm) {
  const runningNow = () => runningIn(app.store.get().sessions ?? [], c.projectId, c.checkout);
  const running = runningNow();
  const really = (running: Session[]) =>
    app.store.set({ dialog: { kind: "confirm", ...c.whileRunning(whoIs(running)), busy: c.busy, danger: true, run: c.run } });
  app.store.set({
    dialog: {
      kind: "confirm",
      title: c.title,
      text: c.text + (running.length ? ` ${running.length === 1 ? "A session is" : `${running.length} sessions are`} running in it.` : ""),
      action: running.length ? "Continue..." : c.action,
      busy: c.busy,
      danger: c.danger,
      run: async () => {
        const now = runningNow();
        if (now.length) really(now);
        else await c.run();
      },
    },
  });
}
