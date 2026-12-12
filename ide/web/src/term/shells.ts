// The shells in the dock. They live in the host, so a reloaded page finds them again.
import type { Transport } from "../net/transport.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";
import { termSize } from "../sessions/model.ts";

/** What the dock's shells need from the window. */
export interface ShellsWindow {
  readonly store: Store<Pick<State, "projectId" | "checkout" | "dockTerms" | "dockActive" | "signinTerm">>;
  readonly transport: Pick<Transport, "call" | "on">;
  readOnly(): boolean;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  /** Tells the terminal views that this terminal is closed. */
  dropTerminal(id: string): void;
}

export class Shells {
  #w: ShellsWindow;

  constructor(w: ShellsWindow) {
    this.#w = w;
    // A shell renamed in any window has the name in every window's tab.
    w.transport.on("term.renamed", (t) => this.#named(t));
  }

  #named(t: { id: string; title: string }): void {
    this.#w.store.set((s) => (s.dockTerms.some((x) => x.id === t.id) ? { dockTerms: s.dockTerms.map((x) => (x.id === t.id ? { ...x, title: t.title } : x)) } : {}));
  }

  /** Names a shell. The host keeps the name while the shell runs; a refusal is thrown, for the dialog to show. */
  async rename(id: string, title: string): Promise<void> {
    this.#named(await this.#w.transport.call("term.rename", { id, title }));
  }

  /** Lists the project's shells. "" is the shells opened with no project. */
  async load(projectId: string): Promise<void> {
    const { store, transport } = this.#w;
    await this.#w.attempt(async () => {
      const listed = await transport.call("term.list", { projectId });
      if ((store.get().projectId ?? "") !== projectId) return;
      // The sign-in terminal is opened with no project too; it has its own tab.
      const terminals = listed.terminals.filter((t) => t.id !== store.get().signinTerm);
      store.set((s) => ({
        dockTerms: terminals,
        dockActive: terminals.some((t) => t.id === s.dockActive) ? s.dockActive : terminals.at(-1)?.id,
      }));
    });
  }

  /** Opens a shell in the dock and returns its id, or nothing if it did not open. */
  async open(): Promise<string | undefined> {
    if (this.#w.readOnly()) return undefined;
    const { store, transport } = this.#w;
    const { projectId = "", checkout } = store.get();
    let id: string | undefined;
    await this.#w.attempt(async () => {
      const t = await transport.call("term.open", { projectId, checkout: projectId ? checkout : "", cols: termSize.cols, rows: 8 });
      store.set((s) => ({ dockTerms: [...s.dockTerms, t], dockActive: t.id }));
      id = t.id;
    });
    return id;
  }

  async close(id: string): Promise<void> {
    await this.#w.attempt(() => this.#w.transport.call("term.close", { id }));
    this.#w.store.set((s) => {
      const dockTerms = s.dockTerms.filter((t) => t.id !== id);
      return { dockTerms, dockActive: s.dockActive === id ? dockTerms.at(-1)?.id : s.dockActive };
    });
    this.#w.dropTerminal(id);
  }
}

/**
 * The names the dock's tabs show: a shell's own, and from the second shell
 * of the same name on, its place among them, as "bash (2)".
 */
export function shellTitles(terms: readonly { id: string; title: string }[]): Map<string, string> {
  const seen = new Map<string, number>();
  return new Map(
    terms.map((t) => {
      const n = (seen.get(t.title) ?? 0) + 1;
      seen.set(t.title, n);
      return [t.id, n > 1 ? `${t.title} (${n})` : t.title];
    }),
  );
}
