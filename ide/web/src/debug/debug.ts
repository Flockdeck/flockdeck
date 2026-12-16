// The debugger, for the open project: its breakpoints, the session's state,
// and the stopped thread's frames. The host keeps the breakpoints and runs
// the session; a Watch window has none of it.
import type {
  DebugAdapters, DebugBreakpoint, DebugFileBreakpoints, DebugFrame, DebugScopes, DebugState, DebugThreads, DebugUnplaced, DebugVariable, DebugVariables, RunConfig, Terminal,
} from "../../../proto/ts/proto.ts";
import { readStrings, type Storage } from "../app/storage.ts";
import { createStore, type Store } from "../app/store.ts";
import type { Transport } from "../net/transport.ts";
import { termSize } from "../sessions/model.ts";
import { sentence, visible } from "../app/text.ts";
import { baseOf } from "../files/paths.ts";
import type { Look } from "../editor/linemarks.ts";

export interface DebugView {
  /** The project's breakpoints by path, in line order. */
  breakpoints: Record<string, DebugBreakpoint[]>;
  /** Those of them the running session did not take, and why, by path. */
  unplaced: Record<string, DebugUnplaced[]>;
  /** The watch expressions, kept for the project in this browser. */
  watches: string[];
  /** The project's latest session, in full. */
  status: DebugState | undefined;
  /** The thread shown, and stepped: the one that stopped, or one chosen. */
  thread: number | undefined;
  /** The shown thread's frames, innermost first. */
  frames: DebugFrame[];
  /** The frame shown: its variables, and its line in the editor. */
  frame: number | undefined;
  /** Counts the stops and threads shown, so what was read for an earlier one is read again. */
  stop: number;
  /** A request to put text in Evaluate and focus it, counted so the same text can be asked twice. */
  evaluating: { text: string; n: number } | undefined;
  /** What the host found to debug Node.js with, once it has said. */
  adapters: DebugAdapters | undefined;
}

/** What the debugger needs from the window. */
export interface DebugWindow {
  readonly transport: Pick<Transport, "call">;
  readonly storage: Storage;
  /** The open project and checkout. */
  here(): { projectId: string; checkout: string };
  /** The caret's file and line, if a file has the focus. */
  caret(): { path: string; checkout: string; line: number } | undefined;
  /** A Watch window has no debugger. */
  watchOnly(): boolean;
  readOnly(): boolean;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  say(text: string): void;
  /** Puts the session's terminal in the dock, closing earlier if it is there. */
  dockTerminal(t: Terminal, earlier: string | undefined): void;
  /** Shows the dock's Debug view. */
  showDebug(): void;
  /** Opens a file at a line, as the program stopped there. */
  show(place: { path: string; checkout: string; line: number }): void;
}

export type Step = "continue" | "next" | "stepIn" | "stepOut";

/** The steps of a stopped program, with the key for each. */
export const debugSteps: readonly { how: Step; text: string; key: string }[] = [
  { how: "continue", text: "Continue", key: "F9" },
  { how: "next", text: "Step over", key: "F8" },
  { how: "stepIn", text: "Step into", key: "F7" },
  { how: "stepOut", text: "Step out", key: "Shift+F8" },
];

const empty = (): DebugView => ({
  breakpoints: {}, unplaced: {}, watches: [], status: undefined, thread: undefined, frames: [], frame: undefined, stop: 0, evaluating: undefined, adapters: undefined,
});

/** The most watch expressions a project keeps. */
export const maxWatches = 20;

const watchKey = (projectId: string) => "flockdeck.watches." + projectId;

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
    this.store.set({ ...empty(), adapters: this.store.get().adapters });
    if (!projectId || this.#w.watchOnly()) return;
    this.store.set({ watches: readStrings(this.#w.storage, watchKey(projectId)) });
    void this.findAdapters();
    await this.#w.attempt(async () => {
      const [{ files }] = await Promise.all([this.#w.transport.call("debug.breakpoints", { projectId }), this.#refresh(projectId)]);
      if (this.#project === projectId) this.#take(files);
    });
  }

  /** Asks the host what it finds to debug Node.js with, as at the start and after a change to the settings. */
  async findAdapters(): Promise<void> {
    if (this.#w.watchOnly()) return;
    try {
      this.store.set({ adapters: await this.#w.transport.call("debug.adapters", {}) });
    } catch {
      // Debug is then offered, and the host says what it lacks when asked.
    }
  }

  /** Another window, or the session, changed the breakpoints. */
  async breakpointsChanged(projectId: string): Promise<void> {
    if (projectId !== this.#project || this.#w.watchOnly()) return;
    const { files } = await this.#w.transport.call("debug.breakpoints", { projectId });
    if (this.#project === projectId) this.#take(files);
  }

  #take(files: DebugFileBreakpoints[]): void {
    this.store.set({
      breakpoints: Object.fromEntries(files.map((f) => [f.path, f.breakpoints])),
      unplaced: Object.fromEntries(files.filter((f) => f.unplaced?.length).map((f) => [f.path, f.unplaced!])),
    });
  }

  /** Sets a file's breakpoint lines, as the editor now has them; each keeps its condition, hit count and log message. */
  async setLines(path: string, lines: number[]): Promise<void> {
    const was = this.store.get().breakpoints[path] ?? [];
    if (was.map((b) => b.line).join() === lines.join()) return;
    await this.#send(path, carried(was, lines), true);
  }

  /** Sets one breakpoint, with what it has besides its line. A refusal is thrown, for the dialog to show. */
  async setBreakpoint(path: string, bp: DebugBreakpoint): Promise<void> {
    const was = this.store.get().breakpoints[path] ?? [];
    await this.#send(path, [...was.filter((b) => b.line !== bp.line), bp].sort((a, b) => a.line - b.line));
  }

  async removeBreakpoint(path: string, line: number): Promise<void> {
    await this.#send(path, (this.store.get().breakpoints[path] ?? []).filter((b) => b.line !== line));
  }

  // Shows the breakpoints at once, and puts back what was there if the host
  // refuses them: reported as other failures are, or else thrown.
  async #send(path: string, bps: DebugBreakpoint[], report = false): Promise<void> {
    if (this.#w.readOnly()) return;
    const projectId = this.#project;
    const was = this.store.get().breakpoints[path] ?? [];
    this.store.set((s) => ({ breakpoints: { ...s.breakpoints, [path]: bps } }));
    const send = async () => {
      const { files } = await this.#w.transport.call("debug.setBreakpoints", { projectId, path, breakpoints: bps });
      if (this.#project === projectId) this.#take(files);
    };
    const putBack = () => this.#project === projectId && this.store.set((s) => ({ breakpoints: { ...s.breakpoints, [path]: was } }));
    if (report) {
      if (!(await this.#w.attempt(send))) putBack();
      return;
    }
    try {
      await send();
    } catch (e) {
      putBack();
      throw e;
    }
  }

  /** Debugs a run configuration as shown, with the program in a terminal of the dock, in the window's checkout or the one given. */
  async start(run: RunConfig, checkout = this.#w.here().checkout): Promise<void> {
    const { projectId } = this.#w.here();
    await this.#launch(() => this.#w.transport.call("debug.start", { projectId, checkout, id: run.id, command: run.command, cols: termSize.cols, rows: 8, replace: this.#terminal }));
  }

  /** Debugs one test function of the package in a folder of the window's checkout or the one given. */
  async startTest(dir: string, test: string, checkout = this.#w.here().checkout): Promise<void> {
    const { projectId } = this.#w.here();
    await this.#launch(() => this.#w.transport.call("debug.startTest", { projectId, checkout, dir, test, cols: termSize.cols, rows: 8, replace: this.#terminal }));
  }

  /** Debugs one test of a JavaScript or TypeScript file, named with its suites, as the node --test or vitest configuration run runs it. */
  async startJSTest(run: RunConfig, file: string, name: string[], checkout = this.#w.here().checkout): Promise<void> {
    const { projectId } = this.#w.here();
    await this.#launch(() => this.#w.transport.call("debug.startTest", { projectId, checkout, id: run.id, file, name, cols: termSize.cols, rows: 8, replace: this.#terminal }));
  }

  async #launch(start: () => Promise<{ terminal: Terminal }>): Promise<void> {
    if (this.#w.readOnly()) return;
    // A new session's values are not compared with the last one's.
    this.#lastValues.clear();
    this.#lastStop.clear();
    this.#changedAt.clear();
    await this.#w.attempt(async () => {
      const earlier = this.#terminal;
      const { terminal } = await start();
      this.#terminal = terminal.id;
      this.#w.dockTerminal(terminal, earlier);
      this.#w.showDebug();
    });
  }

  /** Continues or steps the thread shown. */
  async step(how: Step): Promise<void> {
    const s = this.store.get().status;
    const thread = this.store.get().thread;
    if (s?.state !== "stopped" || !thread) return;
    await this.#w.attempt(() => this.#w.transport.call(`debug.${how}`, { session: s.session, thread }));
  }

  /** Runs the thread shown to the caret's line. */
  async runToCursor(): Promise<void> {
    const s = this.store.get().status;
    const thread = this.store.get().thread;
    if (s?.state !== "stopped" || !thread) return this.#w.say("Run to cursor works while the program is stopped.");
    const at = this.#w.caret();
    if (!at || at.checkout !== (s.checkout ?? "")) return this.#w.say("Put the caret on a line of a file of the program to run to it.");
    await this.#w.attempt(() => this.#w.transport.call("debug.runTo", { session: s.session, thread, path: at.path, line: at.line }));
  }

  /** Stops the running program where it is. In Go every goroutine stops. */
  async pause(): Promise<void> {
    const s = this.store.get().status;
    if (s?.state !== "running") return;
    await this.#w.attempt(() => this.#w.transport.call("debug.pause", { session: s.session, thread: 0 }));
  }

  async stop(): Promise<void> {
    const s = this.store.get().status;
    if (!s || s.state === "ended") return;
    await this.#w.attempt(() => this.#w.transport.call("debug.stop", { session: s.session }));
  }

  /** The stopped program's threads, or goroutines. */
  threads(): Promise<DebugThreads> {
    return this.#w.transport.call("debug.threads", { session: this.#session() });
  }

  /** Shows another thread: its frames, the top one chosen. */
  async selectThread(thread: number): Promise<void> {
    const status = this.store.get().status;
    if (status?.state !== "stopped") return;
    const tick = this.#tick;
    await this.#w.attempt(async () => {
      const { frames } = await this.#w.transport.call("debug.stack", { session: status.session, thread });
      if (tick === this.#tick) this.#showFrames(thread, frames);
    });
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

  /** Sets a child, by name, of the scope or variable ref to a value, as the stopped program has it. */
  setVariable(ref: number, name: string, value: string): Promise<DebugVariable> {
    return this.#w.transport.call("debug.setVariable", { session: this.#session(), ref, name, value });
  }

  /** Reads an expression in a frame of the stopped program, for a watch or Evaluate. */
  evaluate(frame: number, expression: string): Promise<DebugVariable> {
    return this.#w.transport.call("debug.evaluate", { session: this.#session(), frame, expression });
  }

  /** Shows the Debug view with the text in Evaluate, ready to read. */
  askEvaluate(text: string): void {
    if (this.#w.watchOnly()) return;
    this.#w.showDebug();
    this.store.set((s) => ({ evaluating: { text: text.trim(), n: (s.evaluating?.n ?? 0) + 1 } }));
  }

  // Each watch's value at the last stop, read in the top frame, for marking one that changed.
  #lastValues = new Map<string, string>();

  /**
   * Whether a watch read in the top frame at a stop has another value than at
   * the stop before. Each stop's value is kept for the next; the first is
   * not a change.
   */
  watchChanged(expression: string, stop: number, value: string): boolean {
    const key = expression;
    const was = this.#lastValues.get(key);
    const at = this.#lastStop.get(key);
    // Read again at the same stop, such as when the view redraws: the answer stands.
    if (at === stop) return this.#changedAt.get(key) ?? false;
    const changed = was !== undefined && was !== value;
    this.#lastValues.set(key, value);
    this.#lastStop.set(key, stop);
    this.#changedAt.set(key, changed);
    return changed;
  }
  #lastStop = new Map<string, number>();
  #changedAt = new Map<string, boolean>();

  addWatch(expression: string): void {
    const e = expression.trim();
    const { watches } = this.store.get();
    if (!e || watches.includes(e) || watches.length >= maxWatches) return;
    this.#keepWatches([...watches, e]);
  }

  removeWatch(expression: string): void {
    this.#keepWatches(this.store.get().watches.filter((w) => w !== expression));
  }

  #keepWatches(watches: string[]): void {
    this.store.set({ watches });
    if (this.#project) this.#w.storage.setItem(watchKey(this.#project), JSON.stringify(watches));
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
    if (!status.session) return this.store.set({ status: undefined, thread: undefined, frames: [], frame: undefined });
    if (status.state !== "stopped" || !status.thread) return this.store.set({ status, thread: undefined, frames: [], frame: undefined });
    const { frames } = await this.#w.transport.call("debug.stack", { session: status.session, thread: status.thread });
    if (!current()) return;
    this.store.set({ status });
    this.#showFrames(status.thread, frames);
  }

  #showFrames(thread: number, frames: DebugFrame[]): void {
    this.store.set((s) => ({ thread, frames, frame: undefined, stop: s.stop + 1 }));
    const top = frames.find((f) => f.path) ?? frames[0];
    if (top) this.selectFrame(top.id);
  }
}

/**
 * A file's breakpoints after its lines changed to lines. An edit keeps their
 * order, so when the count is the same each moves with its line; otherwise
 * one was set or cleared, and the rest keep theirs.
 */
export function carried(was: readonly DebugBreakpoint[], lines: readonly number[]): DebugBreakpoint[] {
  const sorted = [...lines].sort((a, b) => a - b);
  if (sorted.length === was.length) return was.map((b, i) => ({ ...b, line: sorted[i]! }));
  return sorted.map((line) => was.find((b) => b.line === line) ?? { line });
}

/** The line a file shows the program stopped at, from the frame shown, if it is in this file. */
export function stoppedLine(v: DebugView, checkout: string, path: string): number | undefined {
  if (v.status?.state !== "stopped" || (v.status.checkout ?? "") !== checkout) return undefined;
  const f = v.frames.find((x) => x.id === v.frame);
  return f?.path === path ? f.line : undefined;
}

/** Whether a command runs a Node.js program, as js-debug debugs it. */
export const runsNode = (command: string) => /^\s*(node|npm|npx|pnpm|yarn|tsx|ts-node)(\s|$)/.test(command);

/** Why a configuration cannot be debugged here, if it cannot: go run and go test can, and a Node.js program once the host has js-debug. */
export function whyNoDebug(run: RunConfig, adapters?: DebugAdapters): string | undefined {
  if (/^\s*go\s+(run|test)(\s|$)/.test(run.command)) return undefined;
  if (!runsNode(run.command)) return "Only go run, go test or a node, npm, npx, pnpm, yarn, tsx or ts-node command can be debugged.";
  return noJSDebug(adapters);
}

/** Why a Node.js program cannot be debugged, if the host has said it has no js-debug. */
export function noJSDebug(adapters?: DebugAdapters): string | undefined {
  return adapters?.noJSDebug ? sentence(visible(adapters.noJSDebug)) : undefined;
}

/** How a file's breakpoints look in the gutter, where they are not plain. Their text comes from the program's source, so the window shows it as written. */
export function breakpointLooks(bps: readonly DebugBreakpoint[], unplaced: readonly DebugUnplaced[] = []): { line: number; look: Look }[] {
  const out: { line: number; look: Look }[] = [];
  for (const b of bps) {
    const off = unplaced.find((u) => u.line === b.line);
    const classes = [b.log ? "cm-bp-log" : b.condition || b.hits ? "cm-bp-if" : "", off ? "cm-bp-off" : ""].filter(Boolean);
    if (!classes.length) continue;
    const said = [
      b.log ? `Logs: ${b.log}` : "Breakpoint",
      b.condition && `if ${b.condition}`,
      b.hits && `on hit ${b.hits}`,
    ].filter(Boolean).join(", ");
    out.push({
      line: b.line,
      look: { className: classes.join(" "), title: visible(off ? `${said}. Not set: ${off.message || "the debugger did not take it"}` : said), ...(b.log && { text: "◆" }) },
    });
  }
  return out;
}

/** What the step bar says the session is doing. */
export function stateText(s: DebugState | undefined): string {
  if (!s) return "Not debugging. Debug a run configuration from Run configurations.";
  switch (s.state) {
    case "starting":
      return "Starting...";
    case "running":
      return "Running";
    case "stopped": {
      // Where it stopped is said too, for a screen reader that hears this and not the editor.
      const at = s.path && s.line ? `, ${visible(baseOf(s.path))} line ${s.line}` : "";
      return (s.reason === "breakpoint" ? "Stopped at a breakpoint" : s.reason === "step" ? "Stopped after a step" : s.reason === "pause" ? "Paused" : `Stopped: ${s.reason ?? "paused"}`) + at;
    }
    default:
      return s.error ? `Ended: ${s.error}` : s.exitCode !== undefined ? `Ended with exit code ${s.exitCode}` : "Ended";
  }
}

/** A frame as copied: its function, then where it is, as a stack trace names it. */
export const frameLine = (f: { name: string; path?: string; source?: string; line: number }): string => `${f.name} ${f.path || f.source || ""}:${f.line}`;
