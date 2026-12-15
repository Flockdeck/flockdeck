// Closing a project: what still runs in it is asked about first, and unsaved
// files after that. And reaching a session of a closed project, by opening
// its folder again. Loaded when first used, as both are rare.
import type { Controller } from "../app/controller.ts";
import type { Session } from "../../../proto/ts/proto.ts";
import { plural } from "../app/text.ts";

/** What closing needs of the controller that it keeps to itself. */
export interface Own {
  /** Leaves the closed project for another, or for none. */
  leaveFor(id: string | undefined): void;
  /** Forgets a terminal that was closed. */
  dropTerminal(id: string | undefined): void;
  /** The files of the project open now with unsaved edits. */
  unsavedKeys(): string[];
}

export async function closeProject(app: Controller, own: Own, id: string): Promise<void> {
  await app.attempt(async () => {
    const listed = (app.state.sessions ?? []).filter((s) => s.projectId === id);
    const sessions = listed.filter((s) => s.termId && s.state !== "exited");
    const { terminals } = await app.transport.call("term.list", { projectId: id });
    const closing = app.state.projects?.find((p) => p.id === id);
    const remove = async () => {
      await app.transport.call("projects.close", { id });
      const { projects } = await app.transport.call("projects.list", {});
      app.store.set({ projects });
      if (app.state.projectId === id) own.leaveFor(projects[0]?.id);
      // Its folder opens again with the same id, which brings back its sessions.
      if (closing) app.say(`Closed ${closing.name}.`, { label: "Undo", run: () => void app.reopenProject(closing) });
    };
    const end = async () => {
      // Stopped sessions are ended too, or they stay listed under Other
      // folders as if running.
      for (const s of listed) await app.transport.call("sessions.end", { id: s.id });
      for (const t of terminals) {
        await app.transport.call("term.close", { id: t.id });
        own.dropTerminal(t.id);
      }
      await remove();
      await app.loadSessions();
    };
    // Unsaved files are asked about first, and nothing is ended before that.
    const unsaved = async (then: () => Promise<void>) => {
      const keys = app.state.projectId === id ? own.unsavedKeys() : [];
      if (keys.length === 0) return then();
      app.store.set({ dialog: { kind: "unsaved", keys, then: () => void app.attempt(then) } });
    };
    if (sessions.length + terminals.length === 0) return unsaved(remove);
    const count = (n: number, one: string) => (n ? plural(n, one) : "");
    const what = [count(sessions.length, "Claude session"), count(terminals.length, "shell")].filter(Boolean).join(" and ");
    const name = app.state.projects?.find((p) => p.id === id)?.name ?? "the project";
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Close ${name}?`,
        text: `Still running: ${what}. If you keep them running, they are there when you reopen the project.`,
        action: "Close, keep running",
        busy: "Closing...",
        run: () => unsaved(remove),
        other: { action: "End them and close", run: () => unsaved(end) },
      },
    });
  });
}

/**
 * Offers to open again the closed project session s runs in. The host
 * remembers the folders of closed projects; one it has forgotten, or a device
 * that may only watch, is told what to do instead.
 */
export async function offerReopen(app: Controller, s: Session): Promise<void> {
  app.store.set((st) => (st.toast?.sessionId === s.id ? { toast: undefined } : {}));
  const known = app.readOnly
    ? undefined
    : await app.transport.call("projects.closed", {}).then(
        (r) => r.projects.find((p) => p.id === s.projectId),
        () => undefined,
      );
  if (!known) return app.say(`Open the project again to reach ${s.name}.`);
  app.store.set({
    dialog: {
      kind: "confirm",
      title: `Reopen ${known.name}?`,
      text: `${s.name} runs in a project that was closed. Opening it again brings its sessions back.`,
      facts: [["Folder", known.root]],
      action: "Reopen project",
      busy: "Opening...",
      run: async () => {
        const error = await app.openProject(known.root);
        if (error) throw new Error(error);
        app.openSession(s.id);
      },
    },
  });
}
