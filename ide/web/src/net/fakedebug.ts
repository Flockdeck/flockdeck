// The fake host's debugger: a session that walks the lines of the file its
// first breakpoint is in, as a program running top to bottom would, Repeat
// times. Step into enters a function "inner" at line 1, and step out returns
// to the next line. Its variables match the host tests' fake adapter, and
// watches know n and items. While a session lasts, a breakpoint past line
// Lines, or with a condition other than "true" or "false", is unplaced. A hit
// count is a number, the hit to stop on; a logpoint writes to the session's
// terminal. There are two threads, main and worker.
import type { DebugBreakpoint, DebugFrame, DebugState, DebugUnplaced, DebugVariable, Events, RunConfig, Terminal } from "../../../proto/ts/proto.ts";
import { HostError } from "./transport.ts";

export interface FakeDebugHost {
  run(projectId: string, id: string): RunConfig | undefined;
  terminal(projectId: string, title: string, cols: number, rows: number, text: string): Terminal;
  print(terminal: string, text: string): void;
  closeTerminal(id: string): void;
  emit<E extends keyof Events>(event: E, data: Events[E]): void;
}

interface Running {
  state: DebugState;
  path: string;
  terminal: string;
  frames: { name: string; line: number }[]; // innermost last
  hits: Map<number, number>;
  pass: number;
}

const noJSDebug = "to debug Node.js programs, install js-debug and give the path to its dapDebugServer.js in Settings > Editor, under Debugging";

export class FakeDebug {
  /** The variables set, as debug.setVariable was asked. */
  set: { ref: number; name: string; value: string }[] = [];
  /** The lines of the program, as the adapter sees them. */
  lines = 100;
  /** How many times the program walks its file, as a loop would. */
  repeat = 1;
  /** Past its last breakpoint the program runs until paused or stopped, not to its end. */
  keepRunning = false;
  breakpoints = new Map<string, Record<string, DebugBreakpoint[]>>();
  /** Each project's latest session, by project. */
  sessions = new Map<string, Running>();
  /** The tests debugged one at a time, from the gutter. */
  tested: { dir: string; test: string }[] = [];
  /** The JavaScript tests debugged from the gutter. */
  testedJS: { id: string; file: string; name: string[] }[] = [];
  /** How js-debug starts, or undefined for a host without it. */
  jsDebug: string | undefined = "js-debug-adapter";
  #h: FakeDebugHost;
  #n = 0;

  constructor(h: FakeDebugHost) {
    this.#h = h;
  }

  #needJSDebug(): void {
    if (!this.jsDebug) throw new HostError("unavailable", noJSDebug);
  }

  answer(method: string, p: any): unknown {
    switch (method) {
      case "debug.breakpoints":
        return this.#listed(p.projectId);
      case "debug.setBreakpoints": {
        const mine = { ...this.breakpoints.get(p.projectId) };
        const bps = [...new Map((p.breakpoints as DebugBreakpoint[]).map((b) => [b.line, b])).values()].sort((a, b) => a.line - b.line);
        if (bps.some((b) => /^(call|dlv)\b/i.test(b.condition ?? "") || /\{\s*(call|dlv)\b/i.test(b.log ?? ""))) {
          throw new HostError("invalid", "an expression here reads values; it cannot call a function or run a debugger command");
        }
        if (bps.some((b) => b.hits && !/^(==|!=|>=|<=|>|<|%)?\s*\d+$/.test(b.hits))) throw new HostError("invalid", "a hit count is a number, or one after ==, !=, >, >=, <, <= or %, such as >= 5");
        if (bps.length) mine[p.path] = bps;
        else delete mine[p.path];
        this.breakpoints.set(p.projectId, mine);
        this.#h.emit("debug.breakpointsChanged", { projectId: p.projectId });
        return this.#listed(p.projectId);
      }
      case "debug.adapters":
        return this.jsDebug ? { jsDebug: this.jsDebug } : { noJSDebug };
      case "debug.start": {
        const run = this.#h.run(p.projectId, p.id);
        if (!run) throw new HostError("not_found", "that run configuration is gone");
        if (run.command !== p.command) throw new HostError("conflict", `${run.name} has changed since it was shown; check the command and debug it again`);
        if (!/^go (run|test)\b/.test(run.command) && !/^(node|npm|npx|pnpm|yarn|tsx|ts-node)\b/.test(run.command)) {
          throw new HostError("invalid", "only go run, go test or a node, npm, npx, pnpm, yarn, tsx or ts-node command can be debugged");
        }
        if (!/^go /.test(run.command)) this.#needJSDebug();
        return this.#begin(p, `Debug: ${run.name}`, run.id);
      }
      case "debug.startTest":
        if (p.id) {
          const run = this.#h.run(p.projectId, p.id);
          if (!run) throw new HostError("not_found", "that run configuration is gone");
          this.#needJSDebug();
          this.testedJS.push({ id: p.id, file: p.file, name: p.name });
          return this.#begin(p, `Debug: ${p.name.join(" > ")}`, "");
        }
        if (!/^(Test|Fuzz|Example)\w*$/.test(p.test)) throw new HostError("invalid", "name a test function, such as TestParse");
        this.tested.push({ dir: p.dir, test: p.test });
        return this.#begin(p, `Debug: ${p.test}`, "");
      case "debug.status":
        return this.sessions.get(p.projectId)?.state ?? { session: "", projectId: p.projectId, run: "", state: "" };
    }
    const s = [...this.sessions.values()].find((x) => x.state.session === p.session);
    if (!s || s.state.state === "ended") throw new HostError("not_found", "that debug session has ended");
    const top = s.frames.at(-1)!;
    switch (method) {
      case "debug.pause":
        if (s.state.state !== "running") throw new HostError("conflict", "the program is not running");
        setTimeout(() => this.#stop(s, top.line || 1, "pause", p.thread || 1), 0);
        return {};
      case "debug.evaluate": {
        if (/^(call|dlv)\b/i.test(p.expression.trim())) throw new HostError("invalid", "an expression here reads values; it cannot call a function or run a debugger command");
        const known: Record<string, DebugVariable> = {
          n: { name: "n", value: String(top.line), type: "int" },
          items: { name: "items", value: "[]int len: 250", type: "[]int", ref: 2000, indexed: 250 },
        };
        const v = known[p.expression.trim()];
        if (!v) throw new HostError("invalid", `could not find symbol value for ${p.expression}`);
        return v;
      }
      case "debug.threads":
        return { threads: [{ id: 1, name: "main" }, { id: 2, name: "worker" }] };
      case "debug.stop":
        this.#end(s);
        return {};
      case "debug.continue":
        s.frames = s.frames.slice(0, 1);
        this.#running(s);
        setTimeout(() => this.#runFrom(s, s.frames[0]!.line + 1), 0);
        return {};
      case "debug.runTo":
        if (p.path !== s.path || p.line > this.lines) throw new HostError("invalid", `the program cannot stop at line ${p.line}`);
        s.frames = s.frames.slice(0, 1);
        this.#running(s);
        setTimeout(() => this.#stop(s, p.line, "breakpoint"), 0);
        return {};
      case "debug.next":
        this.#running(s);
        setTimeout(() => this.#stop(s, top.line + 1, "step"), 0);
        return {};
      case "debug.stepIn":
        this.#running(s);
        s.frames.push({ name: "main.inner", line: 0 });
        setTimeout(() => this.#stop(s, 1, "step"), 0);
        return {};
      case "debug.stepOut":
        this.#running(s);
        if (s.frames.length > 1) s.frames.pop();
        setTimeout(() => this.#stop(s, s.frames.at(-1)!.line + 1, "step"), 0);
        return {};
      case "debug.stack": {
        if (p.thread === 2) return { frames: [{ id: 50, name: "main.worker", path: s.path, line: 2, col: 1 }] };
        const frames: DebugFrame[] = s.frames.map((f, i) => ({ id: i + 1, name: f.name, path: s.path, line: f.line, col: 1 })).reverse();
        frames.push({ id: 99, name: "runtime.main", source: "proc.go", line: 250, col: 1 });
        return { frames };
      }
      case "debug.scopes":
        return { scopes: [{ name: "Locals", ref: 1000 + p.frame }] };
      case "debug.variables":
        return { variables: variables(p.ref, p.start ?? 0, p.count ?? 0) };
      case "debug.setVariable": {
        if (/^(call|dlv)\b/i.test(p.value.trim())) throw new HostError("invalid", "an expression here reads values; it cannot call a function or run a debugger command");
        if (p.name !== "n" || !/^\d+$/.test(p.value.trim())) throw new HostError("invalid", `cannot set ${p.name} to ${p.value}`);
        this.set.push({ ref: p.ref, name: p.name, value: p.value });
        return { name: p.name, value: p.value.trim(), type: "int" };
      }
    }
    throw new HostError("not_found", `the fake has no ${method}`);
  }

  // Why a breakpoint is not taken, if it is not.
  #why(b: DebugBreakpoint): string | undefined {
    if (b.line > this.lines) return "no code at this line";
    if (b.condition && b.condition !== "true" && b.condition !== "false") return "could not parse the condition";
    return undefined;
  }

  #begin(p: { projectId: string; checkout?: string; cols: number; rows: number; replace?: string }, title: string, run: string) {
    const old = this.sessions.get(p.projectId);
    if (old && old.state.state !== "ended") this.#end(old);
    if (p.replace) this.#h.closeTerminal(p.replace);
    const terminal = this.#h.terminal(p.projectId, title, p.cols, p.rows, "$ dlv dap\r\n");
    const files = this.#listed(p.projectId).files;
    const s: Running = {
      state: { session: `d${++this.#n}`, projectId: p.projectId, checkout: p.checkout, run, state: "starting" },
      path: files[0]?.path ?? "",
      terminal: terminal.id,
      frames: [{ name: "main.main", line: 0 }],
      hits: new Map(),
      pass: 0,
    };
    this.sessions.set(p.projectId, s);
    this.#publish(s);
    this.#h.emit("debug.breakpointsChanged", { projectId: p.projectId });
    setTimeout(() => this.#runFrom(s, 1), 0);
    return { session: s.state.session, terminal };
  }

  #listed(projectId: string) {
    const mine = this.breakpoints.get(projectId) ?? {};
    const live = [...this.sessions.values()].some((s) => s.state.projectId === projectId && s.state.state !== "ended");
    return {
      files: Object.keys(mine).sort().map((path) => {
        const unplaced: DebugUnplaced[] = live ? mine[path]!.flatMap((b) => (this.#why(b) ? [{ line: b.line, message: this.#why(b)! }] : [])) : [];
        return { path, breakpoints: mine[path]!, ...(unplaced.length && { unplaced }) };
      }),
    };
  }

  #publish(s: Running): void {
    const { session, projectId, run, state } = s.state;
    this.#h.emit("debug.state", { session, projectId, run, state });
  }

  #running(s: Running): void {
    s.state = { ...s.state, state: "running", thread: undefined, reason: undefined, path: undefined, line: undefined };
    this.#publish(s);
  }

  #stop(s: Running, line: number, reason: string, thread = 1): void {
    if (s.state.state === "ended") return;
    s.frames.at(-1)!.line = line;
    s.state = { ...s.state, state: "stopped", thread, reason, path: s.path, line };
    this.#publish(s);
  }

  // Walks on from line to the next breakpoint that stops, writing what logpoints say on the way.
  #runFrom(s: Running, line: number): void {
    const bps = (this.breakpoints.get(s.state.projectId)?.[s.path] ?? []).filter((b) => !this.#why(b) && b.condition !== "false");
    for (;;) {
      for (const b of bps) {
        if (b.line < line) continue;
        const hit = (s.hits.get(b.line) ?? 0) + 1;
        s.hits.set(b.line, hit);
        if (b.hits && Number(b.hits.replace(/\D/g, "")) !== hit) continue;
        if (b.log) {
          this.#h.print(s.terminal, b.log.replaceAll("{n}", "3") + "\r\n");
          continue;
        }
        return this.#stop(s, b.line, "breakpoint");
      }
      if (++s.pass >= this.repeat) return this.keepRunning ? this.#running(s) : this.#end(s, 0);
      line = 1;
    }
  }

  #end(s: Running, exitCode?: number): void {
    s.state = { ...s.state, state: "ended", thread: undefined, reason: undefined, path: undefined, line: undefined, exitCode };
    this.#publish(s);
    this.#h.emit("debug.breakpointsChanged", { projectId: s.state.projectId });
  }
}

function variables(ref: number, start: number, count: number): DebugVariable[] {
  if (ref === 2000) return Array.from({ length: Math.max(0, Math.min(count, 250 - start)) }, (_, i) => ({ name: `[${start + i}]`, value: String((start + i) * 2), type: "int" }));
  if (ref === 3000) return [{ name: "Port", value: "8080", type: "int" }];
  if (ref > 1000 && ref < 2000)
    return [
      { name: "n", value: "3", type: "int" },
      { name: "items", value: "[]int len: 250, cap: 250, [...]", type: "[]int", ref: 2000, indexed: 250 },
      { name: "opts", value: "main.Options {Port: 8080}", type: "main.Options", ref: 3000 },
    ];
  return [];
}
