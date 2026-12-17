// Run configurations: a project's named commands, each run in a shell of the
// dock. The host keeps them; the window remembers which it ran last.
import type { EnvVar, RunConfig, Terminal } from "../../../proto/ts/proto.ts";
import { plural } from "../app/text.ts";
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
  /** Puts a terminal in the dock, in place of earlier if that is there. */
  dockTerminal(t: Terminal, earlier: string | undefined): void;
  /** Opens the list of configurations, to see one that changed before it runs. */
  showList(): void;
  say(text: string): void;
}

export class Runs {
  #w: RunsWindow;
  /** The configuration each run's shell is of, as it was run, by the shell's id. */
  #ran = new Map<string, Omit<LastRun, "termId">>();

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
   * Runs the configuration as shown, in a shell of the dock, in the window's
   * checkout or the one given. The shell its last run opened is closed first,
   * as a rerun replaces it.
   */
  async start(run: RunConfig, checkout = this.#w.store.get().checkout): Promise<void> {
    const { projectId = "", lastRun } = this.#w.store.get();
    await this.#launch(run, checkout, lastRun?.projectId === projectId && lastRun.id === run.id ? lastRun.termId : undefined);
  }

  /** Runs the configuration in a new shell of the dock, closing the shell earlier first if it is there. */
  async #launch(run: RunConfig, checkout: string, earlier: string | undefined): Promise<void> {
    if (this.#w.readOnly()) return;
    const { store, transport } = this.#w;
    const { projectId = "", dockTerms } = store.get();
    const replace = dockTerms.some((t) => t.id === earlier) ? earlier : undefined;
    await this.#w.attempt(async () => {
      try {
        const t = await transport.call("runs.start", { projectId, checkout, id: run.id, command: run.command, cols: termSize.cols, rows: 8, replace });
        this.#w.dockTerminal(t, replace);
        // Only the shells still in the dock are remembered.
        const open = new Set(store.get().dockTerms.map((x) => x.id));
        for (const id of this.#ran.keys()) if (!open.has(id)) this.#ran.delete(id);
        this.#ran.set(t.id, { projectId, id: run.id, command: run.command });
        store.set({ lastRun: { projectId, id: run.id, command: run.command, termId: t.id } });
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
    const { projectId, lastRun } = this.#w.store.get();
    if (!lastRun || lastRun.projectId !== projectId) {
      this.#w.showList();
      return this.#w.say("Nothing has run in this project yet. Pick a configuration to run.");
    }
    const run = this.#unchanged(lastRun);
    if (run) await this.start(run);
  }

  /** Whether the shell is a run's, which again can run once more. */
  ranIn(termId: string): boolean {
    return this.#ran.has(termId);
  }

  /** Runs the configuration of a run's shell again, as it was run, in place of that shell. */
  async again(termId: string): Promise<void> {
    const ran = this.#ran.get(termId);
    const run = ran && this.#unchanged(ran);
    if (run) await this.#launch(run, this.#w.store.get().checkout, termId);
  }

  /**
   * The configuration as it was run, if it is still that. One that has
   * changed since, or is gone, is not: the list opens so the new one can be seen.
   */
  #unchanged(ran: Omit<LastRun, "termId">): RunConfig | undefined {
    const run = this.#w.store.get().runs.find((r) => r.id === ran.id);
    if (run && run.command === ran.command) return run;
    this.#w.showList();
    this.#w.say(run ? `${run.name} has changed since it last ran. Check the command and run it from the list.` : "That configuration is gone.");
    return undefined;
  }
}

/** A configuration's variables as the dialog writes them: one NAME=value a line. */
export const envText = (env: EnvVar[] | undefined): string => (env ?? []).map((v) => `${v.name}=${v.value}`).join("\n");

/**
 * The variables of the dialog's text, or what is wrong with it: each line not
 * blank is NAME=value, a name a shell can set, each once.
 */
export function parseEnv(text: string): { env: EnvVar[] } | { error: string } {
  const env: EnvVar[] = [];
  const lines = text.split(/\r?\n/);
  for (const [i, line] of lines.entries()) {
    if (!line.trim()) continue;
    const at = line.indexOf("=");
    const name = at < 0 ? line.trim() : line.slice(0, at).trim();
    if (at < 0 || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) return { error: `Line ${i + 1} is not NAME=value` };
    if (env.some((v) => v.name === name)) return { error: `${name} is set twice` };
    env.push({ name, value: line.slice(at + 1) });
  }
  return { env };
}

/** What a configuration sets in its environment, in a few words, or "". */
export function envSummary(r: RunConfig): string {
  const parts = [];
  if (r.envFile) parts.push(`env file ${r.envFile}`);
  if (r.env?.length) parts.push(plural(r.env.length, "variable"));
  return parts.join(", ");
}
