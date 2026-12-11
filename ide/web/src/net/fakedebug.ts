// The fake host's debugger: a session that walks the lines of the file its
// first breakpoint is in, as a program running top to bottom would. Step into
// enters a function "inner" at line 1, and step out returns to the next line.
// Its variables match the host tests' fake adapter, and watches know n and
// items. While a session lasts, a breakpoint past line Lines is unplaced.
import type {
  DebugFrame,
  DebugState,
  DebugVariable,
  Events,
  RunConfig,
  Terminal,
} from "../../../proto/ts/proto.ts";
import { HostError } from "./transport.ts";

export interface FakeDebugHost {
  run(projectId: string, id: string): RunConfig | undefined;
  terminal(
    projectId: string,
    title: string,
    cols: number,
    rows: number,
    text: string,
  ): Terminal;
  closeTerminal(id: string): void;
  emit<E extends keyof Events>(event: E, data: Events[E]): void;
}

interface Running {
  state: DebugState;
  path: string;
  frames: { name: string; line: number }[]; // innermost last
}

export class FakeDebug {
  /** The lines of the program, as the adapter sees them. */
  lines = 100;
  /** Past its last breakpoint the program runs until paused or stopped, not to its end. */
  keepRunning = false;
  breakpoints = new Map<string, Record<string, number[]>>();
  /** Each project's latest session, by project. */
  sessions = new Map<string, Running>();
  #h: FakeDebugHost;
  #n = 0;

  constructor(h: FakeDebugHost) {
    this.#h = h;
  }

  answer(method: string, p: any): unknown {
    switch (method) {
      case "debug.breakpoints":
        return this.#listed(p.projectId);
      case "debug.setBreakpoints": {
        const mine = { ...this.breakpoints.get(p.projectId) };
        const lines = [...new Set<number>(p.lines)].sort((a, b) => a - b);
        if (lines.length) mine[p.path] = lines;
        else delete mine[p.path];
        this.breakpoints.set(p.projectId, mine);
        this.#h.emit("debug.breakpointsChanged", { projectId: p.projectId });
        return this.#listed(p.projectId);
      }
      case "debug.start": {
        const run = this.#h.run(p.projectId, p.id);
        if (!run)
          throw new HostError("not_found", "that run configuration is gone");
        if (run.command !== p.command)
          throw new HostError(
            "conflict",
            `${run.name} has changed since it was shown; check the command and debug it again`,
          );
        if (!/^go (run|test)\b/.test(run.command))
          throw new HostError(
            "invalid",
            "only a go run or go test command can be debugged",
          );
        const old = this.sessions.get(p.projectId);
        if (old && old.state.state !== "ended") this.#end(old);
        if (p.replace) this.#h.closeTerminal(p.replace);
        const terminal = this.#h.terminal(
          p.projectId,
          `Debug: ${run.name}`,
          p.cols,
          p.rows,
          "$ dlv dap\r\n",
        );
        const files = this.#listed(p.projectId).files;
        const s: Running = {
          state: {
            session: `d${++this.#n}`,
            projectId: p.projectId,
            checkout: p.checkout,
            run: run.id,
            state: "starting",
          },
          path: files[0]?.path ?? "",
          frames: [{ name: "main.main", line: 0 }],
        };
        this.sessions.set(p.projectId, s);
        this.#publish(s);
        this.#h.emit("debug.breakpointsChanged", { projectId: p.projectId });
        setTimeout(() => this.#runFrom(s, 1), 0);
        return { session: s.state.session, terminal };
      }
      case "debug.status":
        return (
          this.sessions.get(p.projectId)?.state ?? {
            session: "",
            projectId: p.projectId,
            run: "",
            state: "",
          }
        );
    }
    const s = [...this.sessions.values()].find(
      (x) => x.state.session === p.session,
    );
    if (!s || s.state.state === "ended")
      throw new HostError("not_found", "that debug session has ended");
    const top = s.frames.at(-1)!;
    switch (method) {
      case "debug.pause":
        if (s.state.state !== "running")
          throw new HostError("conflict", "the program is not running");
        setTimeout(() => this.#stop(s, top.line || 1, "pause"), 0);
        return {};
      case "debug.evaluate": {
        if (/^(call|dlv)\b/i.test(p.expression.trim()))
          throw new HostError(
            "invalid",
            "a watch reads values; it cannot call a function or run a debugger command",
          );
        const known: Record<string, DebugVariable> = {
          n: { name: "n", value: String(top.line), type: "int" },
          items: {
            name: "items",
            value: "[]int len: 250",
            type: "[]int",
            ref: 2000,
            indexed: 250,
          },
        };
        const v = known[p.expression.trim()];
        if (!v)
          throw new HostError(
            "invalid",
            `could not find symbol value for ${p.expression}`,
          );
        return v;
      }
      case "debug.stop":
        this.#end(s);
        return {};
      case "debug.continue":
        s.frames = s.frames.slice(0, 1);
        this.#running(s);
        setTimeout(() => this.#runFrom(s, s.frames[0]!.line + 1), 0);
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
        const frames: DebugFrame[] = s.frames
          .map((f, i) => ({
            id: i + 1,
            name: f.name,
            path: s.path,
            line: f.line,
            col: 1,
          }))
          .reverse();
        frames.push({
          id: 99,
          name: "runtime.main",
          source: "proc.go",
          line: 250,
          col: 1,
        });
        return { frames };
      }
      case "debug.scopes":
        return { scopes: [{ name: "Locals", ref: 1000 + p.frame }] };
      case "debug.variables":
        return { variables: variables(p.ref, p.start ?? 0, p.count ?? 0) };
    }
    throw new HostError("not_found", `the fake has no ${method}`);
  }

  #listed(projectId: string) {
    const mine = this.breakpoints.get(projectId) ?? {};
    const live = [...this.sessions.values()].some(
      (s) => s.state.projectId === projectId && s.state.state !== "ended",
    );
    return {
      files: Object.keys(mine)
        .sort()
        .map((path) => {
          const unplaced = live
            ? mine[path]!.filter((n) => n > this.lines)
            : [];
          return {
            path,
            lines: mine[path]!,
            ...(unplaced.length && { unplaced }),
          };
        }),
    };
  }

  #publish(s: Running): void {
    const { session, projectId, run, state } = s.state;
    this.#h.emit("debug.state", { session, projectId, run, state });
  }

  #running(s: Running): void {
    s.state = {
      ...s.state,
      state: "running",
      thread: undefined,
      reason: undefined,
      path: undefined,
      line: undefined,
    };
    this.#publish(s);
  }

  #stop(s: Running, line: number, reason: string): void {
    if (s.state.state === "ended") return;
    s.frames.at(-1)!.line = line;
    s.state = {
      ...s.state,
      state: "stopped",
      thread: 1,
      reason,
      path: s.path,
      line,
    };
    this.#publish(s);
  }

  #runFrom(s: Running, line: number): void {
    const next = (this.breakpoints.get(s.state.projectId)?.[s.path] ?? []).find(
      (n) => n >= line,
    );
    if (next === undefined)
      return this.keepRunning ? this.#running(s) : this.#end(s, 0);
    this.#stop(s, next, "breakpoint");
  }

  #end(s: Running, exitCode?: number): void {
    s.state = {
      ...s.state,
      state: "ended",
      thread: undefined,
      reason: undefined,
      path: undefined,
      line: undefined,
      exitCode,
    };
    this.#publish(s);
    this.#h.emit("debug.breakpointsChanged", { projectId: s.state.projectId });
  }
}

function variables(ref: number, start: number, count: number): DebugVariable[] {
  if (ref === 2000)
    return Array.from(
      { length: Math.max(0, Math.min(count, 250 - start)) },
      (_, i) => ({
        name: `[${start + i}]`,
        value: String((start + i) * 2),
        type: "int",
      }),
    );
  if (ref === 3000) return [{ name: "Port", value: "8080", type: "int" }];
  if (ref > 1000 && ref < 2000)
    return [
      { name: "n", value: "3", type: "int" },
      {
        name: "items",
        value: "[]int len: 250, cap: 250, [...]",
        type: "[]int",
        ref: 2000,
        indexed: 250,
      },
      {
        name: "opts",
        value: "main.Options {Port: 8080}",
        type: "main.Options",
        ref: 3000,
      },
    ];
  return [];
}
