// The debugger, for the open project: its breakpoints, the session's state,
// and the stopped thread's frames. The host keeps the breakpoints and runs
// the session; a Watch window has none of it.
import type { DebugFrame, DebugScopes, DebugState, DebugVariables, RunConfig, Terminal } from "../../../proto/ts/proto.ts";
import { createStore, type Store } from "../app/store.ts";
import type { Transport } from "../net/transport.ts";
import { termSize } from "../sessions/model.ts";

export interface DebugView {
  /** The project's breakpoints: lines counted from 1, by path. */
  breakpoints: Record<string, number[]>;
  /** The project's latest session, in full. */
  status: DebugState | undefined;
  /** The stopped thread's frames, innermost first. */
  frames: DebugFrame[];
  /** The frame shown: its variables, and its line in the editor. */
  frame: number | undefined;
  /** Counts the stops, so what was read at an earlier one is read again. */
  stop: number;
}

/** What the debugger needs from the window. */
export interface DebugWindow {
  readonly transport: Pick<Transport, "call">;
  /** The open project and checkout. */
  here(): { projectId: string; checkout: string };
  /** A Watch window has no debugger. */
  watchOnly(): boolean;
  readOnly(): boolean;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  /** Puts the session's terminal in the dock, closing earlier if it is there. */
  dockTerminal(t: Terminal, earlier: string | undefined): void;
  /** Shows the dock's Debug view. */
  showDebug(): void;
  /** Opens a file at a line, as the program stopped there. */
  show(place: { path: string; checkout: string; line: number }): void;
}

export type Step = "continue" | "next" | "stepIn" | "stepOut";

const empty = (): DebugView => ({ breakpoints: {}, status: undefined, frames: [], frame: undefined, stop: 0 });

export class Debug {
  readonly store: Store<DebugView> = createStore(empty());
  #w: DebugWindow;
  #project = "";
  // The terminal the project's last session ran in, closed by the next.
  #terminal: string | undefined;
  // Counts state changes, so an answer about an older one is dropped.
  #tick = 0;

  constructor(w: DebugWindow) {
    this.#w = w;
  }

  /** Reads the project's breakpoints and session. */
  async load(projectId: string): Promise<void> {
    this.#project = projectId;
    this.store.set(empty());
    if (!projectId || this.#w.watchOnly()) return;
    await this.#w.attempt(async () => {
      const [{ files }] = await Promise.all([this.#w.transport.call("debug.breakpoints", { projectId }), this.#refresh(projectId)]);
      if (this.#project === projectId) this.store.set({ breakpoints: Object.fromEntries(files.map((f) => [f.path, f.lines])) });
    });
  }

  /** Another window changed the breakpoints. */
  async breakpointsChanged(projectId: string): Promise<void> {
    if (projectId !== this.#project || this.#w.watchOnly()) return;
    const { files } = await this.#w.transport.call("debug.breakpoints", { projectId });
    if (this.#project === projectId) this.store.set({ breakpoints: Object.fromEntries(files.map((f) => [f.path, f.lines])) });
  }

  /** Sets a file's breakpoints, as the editor now has them. */
  async setLines(path: string, lines: number[]): Promise<void> {
    if (this.#w.readOnly()) return;
    const projectId = this.#project;
    const was = this.store.get().breakpoints[path] ?? [];
    if (was.join() === lines.join()) return;
    this.store.set((s) => ({ breakpoints: { ...s.breakpoints, [path]: lines } }));
    const ok = await this.#w.attempt(async () => {
      const { files } = await this.#w.transport.call("debug.setBreakpoints", { projectId, path, lines });
      if (this.#project === projectId) this.store.set({ breakpoints: Object.fromEntries(files.map((f) => [f.path, f.lines])) });
    });
    if (!ok && this.#project === projectId) this.store.set((s) => ({ breakpoints: { ...s.breakpoints, [path]: was } }));
  }

  /** Debugs a run configuration as shown, with the program in a terminal of the dock. */
  async start(run: RunConfig): Promise<void> {
    if (this.#w.readOnly()) return;
    const { projectId, checkout } = this.#w.here();
    await this.#w.attempt(async () => {
      const earlier = this.#terminal;
      const { terminal } = await this.#w.transport.call("debug.start", { projectId, checkout, id: run.id, command: run.command, cols: termSize.cols, rows: 8, replace: earlier });
      this.#terminal = terminal.id;
      this.#w.dockTerminal(terminal, earlier);
      this.#w.showDebug();
    });
  }

  /** Continues or steps the stopped thread. */
  async step(how: Step): Promise<void> {
    const s = this.store.get().status;
    if (s?.state !== "stopped" || !s.thread) return;
    await this.#w.attempt(() => this.#w.transport.call(`debug.${how}`, { session: s.session, thread: s.thread! }));
  }

  async stop(): Promise<void> {
    const s = this.store.get().status;
    if (!s || s.state === "ended") return;
    await this.#w.attempt(() => this.#w.transport.call("debug.stop", { session: s.session }));
  }

  /** Shows a frame: its line in the editor, and its variables. */
  selectFrame(id: number): void {
    const f = this.store.get().frames.find((x) => x.id === id);
    this.store.set({ frame: id });
    const checkout = this.store.get().status?.checkout ?? "";
    if (f?.path) this.#w.show({ path: f.path, checkout, line: f.line });
  }

  scopes(frame: number): Promise<DebugScopes> {
    return this.#w.transport.call("debug.scopes", { session: this.#session(), frame });
  }

  variables(ref: number, page?: { start: number; count: number }): Promise<DebugVariables> {
    return this.#w.transport.call("debug.variables", { session: this.#session(), ref, ...page });
  }

  #session = () => this.store.get().status?.session ?? "";

  /** A session of the project changed: read where it is now. */
  async changed(e: DebugState): Promise<void> {
    if (e.projectId !== this.#project || this.#w.watchOnly()) return;
    await this.#refresh(e.projectId);
  }

  async #refresh(projectId: string): Promise<void> {
    const tick = ++this.#tick;
    const status = await this.#w.transport.call("debug.status", { projectId });
    const current = () => tick === this.#tick && this.#project === projectId;
    if (!current()) return;
    if (!status.session) return this.store.set({ status: undefined, frames: [], frame: undefined });
    if (status.state !== "stopped" || !status.thread) return this.store.set({ status, frames: [], frame: undefined });
    const { frames } = await this.#w.transport.call("debug.stack", { session: status.session, thread: status.thread });
    if (!current()) return;
    this.store.set((s) => ({ status, frames, stop: s.stop + 1 }));
    const top = frames.find((f) => f.path) ?? frames[0];
    if (top) this.selectFrame(top.id);
  }
}

/** The line a file shows the program stopped at, from the frame shown, if it is in this file. */
export function stoppedLine(v: DebugView, checkout: string, path: string): number | undefined {
  if (v.status?.state !== "stopped" || (v.status.checkout ?? "") !== checkout) return undefined;
  const f = v.frames.find((x) => x.id === v.frame);
  return f?.path === path ? f.line : undefined;
}

/** Why a configuration cannot be debugged here, if it cannot: only go run and go test can. */
export function whyNoDebug(run: RunConfig): string | undefined {
  return /^\s*go\s+(run|test)(\s|$)/.test(run.command) ? undefined : "Only a go run or go test command can be debugged.";
}
