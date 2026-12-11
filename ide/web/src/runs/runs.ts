// Run configurations: a project's named commands, each run in a shell of the
// dock. The host keeps them; the window remembers which it ran last.
import type { RunConfig } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";
import { termSize } from "../sessions/model.ts";

/** The configuration run last in the project, as it was run, and its shell. */
export interface LastRun {
  projectId: string;
  id: string;
  command: string;
  termId: string;
}

/** What run configurations need from the window. */
export interface RunsWindow {
  readonly store: Store<Pick<State, "projectId" | "checkout" | "runs" | "runsUnreadable" | "lastRun" | "dockTerms" | "dockActive">>;
  readonly transport: Pick<Transport, "call">;
  readOnly(): boolean;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  /** Shows the dock's terminals. */
  showDock(): void;
  /** Tells the terminal views that this terminal is closed. */
  dropTerminal(id: string): void;
  /** Opens the list of configurations, to see one that changed before it runs. */
  showList(): void;
  say(text: string): void;
}

export class Runs {
  #w: RunsWindow;

  constructor(w: RunsWindow) {
    this.#w = w;
  }

  /** Lists the project's configurations. */
  async load(projectId: string): Promise<void> {
    const { store, transport } = this.#w;
    if (!projectId) return store.set({ runs: [] });
    await this.#w.attempt(async () => {
      const { runs, unreadable } = await transport.call("runs.list", { projectId });
      if (store.get().projectId === projectId) store.set({ runs, runsUnreadable: unreadable });
    });
  }

  /** Tells the host the person has seen that the configurations could not be read. */
  async told(): Promise<void> {
    await this.#w.attempt(async () => {
      await this.#w.transport.call("runs.told", {});
      this.#w.store.set({ runsUnreadable: undefined });
    });
  }

  /** Saves a new configuration, or changes one, and says why not if it could not. */
  async save(run: RunConfig): Promise<void> {
    const projectId = this.#w.store.get().projectId ?? "";
    await this.#w.transport.call("runs.save", { projectId, run });
    await this.load(projectId);
  }

  async remove(id: string): Promise<void> {
    const projectId = this.#w.store.get().projectId ?? "";
    await this.#w.attempt(() => this.#w.transport.call("runs.delete", { projectId, id }));
    await this.load(projectId);
  }

  /**
   * Runs the configuration as shown, in a shell of the dock. The shell its
   * last run opened is closed first, as a rerun replaces it.
   */
  async start(run: RunConfig): Promise<void> {
    if (this.#w.readOnly()) return;
    const { store, transport } = this.#w;
    const { projectId = "", checkout, lastRun, dockTerms } = store.get();
    const earlier = lastRun?.projectId === projectId && lastRun.id === run.id && dockTerms.some((t) => t.id === lastRun.termId) ? lastRun.termId : undefined;
    await this.#w.attempt(async () => {
      try {
        const t = await transport.call("runs.start", { projectId, checkout, id: run.id, command: run.command, cols: termSize.cols, rows: 8, replace: earlier });
        store.set((s) => ({
          dockTerms: [...s.dockTerms.filter((x) => x.id !== earlier), t],
          dockActive: t.id,
          lastRun: { projectId, id: run.id, command: run.command, termId: t.id },
        }));
        if (earlier) this.#w.dropTerminal(earlier);
        this.#w.showDock();
      } catch (e) {
        // Another window changed or deleted it: show what it is now.
        await this.load(projectId);
        throw e;
      }
    });
  }

  /**
   * Runs the last configuration again, as it was run. One that has changed
   * since, or is gone, is not run: the list opens so the new one can be seen.
   */
  async rerun(): Promise<void> {
    if (this.#w.readOnly()) return;
    const { projectId, runs, lastRun } = this.#w.store.get();
    if (!lastRun || lastRun.projectId !== projectId) {
      this.#w.showList();
      return this.#w.say("Nothing has run in this project yet. Pick a configuration to run.");
    }
    const run = runs.find((r) => r.id === lastRun.id);
    if (!run || run.command !== lastRun.command) {
      this.#w.showList();
      return this.#w.say(run ? `${run.name} has changed since it last ran. Check the command and run it from the list.` : "The configuration run last is gone.");
    }
    await this.start(run);
  }
}
