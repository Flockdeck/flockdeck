// The dock's Debug view: the step bar, the stopped program's threads and the
// shown thread's frames, then for the frame shown Evaluate, the watches and
// the variables, each expanded only when clicked. Names and values come from
// the program, so control and bidirectional characters in them are shown,
// not obeyed.
import { useEffect, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import type { DebugState, DebugThread, DebugVariable } from "../../../proto/ts/proto.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { bindingOf, changedOn, comboLabel } from "../settings/model.ts";
import { useStore } from "../app/store.ts";
import { visible } from "../app/text.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { maxWatches, type Step } from "./debug.ts";

/** A page of an array or slice's elements. */
const page = 100;

/** What the step bar says the session is doing. */
export function stateText(s: DebugState | undefined): string {
  if (!s) return "Not debugging. Debug a run configuration from Run configurations.";
  switch (s.state) {
    case "starting":
      return "Starting...";
    case "running":
      return "Running";
    case "stopped":
      return s.reason === "breakpoint" ? "Stopped at a breakpoint" : s.reason === "step" ? "Stopped after a step" : s.reason === "pause" ? "Paused" : `Stopped: ${s.reason ?? "paused"}`;
    default:
      return s.error ? `Ended: ${s.error}` : s.exitCode !== undefined ? `Ended with exit code ${s.exitCode}` : "Ended";
  }
}

const steps: { how: Step; text: string; key: string }[] = [
  { how: "continue", text: "Continue", key: "F9" },
  { how: "next", text: "Step over", key: "F8" },
  { how: "stepIn", text: "Step into", key: "F7" },
  { how: "stepOut", text: "Step out", key: "Shift+F8" },
];

export function DebugDock(p: { children?: ComponentChildren }) {
  const app = useApp();
  const { runs, settings } = useAppPick("runs", "settings");
  const runToKey = comboLabel(bindingOf("runToCursor", changedOn(settings)), isMac());
  const { status, frames, frame, stop } = useStore(app.debug.store);
  const name = runs.find((r) => r.id === status?.run)?.name;
  const stopped = status?.state === "stopped";
  const live = !!status && status.state !== "ended";
  const notStopped = stopped ? undefined : "The program is not stopped";
  return (
    <section class="dock" aria-label="Debug">
      {p.children}
      <div class="dock-head">
        <h2>{name ? `Debug: ${name}` : "Debug"}</h2>
        <div class="debug-steps" role="toolbar" aria-label="Step">
          {steps.map((s) => (
            <Button key={s.how} small label={`${s.text} (${s.key})`} disabledReason={notStopped} onClick={() => void app.debug.step(s.how)}>
              {s.text}
            </Button>
          ))}
          <Button small label={`Run to cursor (${runToKey})`} disabledReason={notStopped} onClick={() => void app.debug.runToCursor()}>
            Run to cursor
          </Button>
          <Button small label="Pause" disabledReason={status?.state === "running" ? undefined : "The program is not running"} onClick={() => void app.debug.pause()}>
            Pause
          </Button>
          <Button small variant="danger" disabledReason={live ? undefined : "Nothing is being debugged"} onClick={() => void app.debug.stop()}>
            Stop
          </Button>
        </div>
        <span class="debug-state muted" role="status">
          {stateText(status)}
        </span>
        <Button small variant="link" onClick={() => app.store.set({ dockView: "terminal" })}>
          Terminal
        </Button>
        <span class="grow" />
        <button type="button" class="icon-btn" aria-label="Hide debug" onClick={() => app.setSizes({ dockOpen: false })}>
          ×
        </button>
      </div>
      {stopped ? (
        <div class="debug-body">
          <div class="debug-frames">
            <Threads key={stop} />
            <ul aria-label="Frames">
              {frames.map((f) => (
                <li key={f.id}>
                  <button type="button" class={f.id === frame ? "on" : ""} aria-current={f.id === frame ? "true" : undefined} onClick={() => app.debug.selectFrame(f.id)}>
                    <span>{visible(f.name)}</span>
                    <span class="muted">
                      {visible(f.path || f.source || "")}:{f.line}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
          {frame !== undefined && (
            <div class="debug-vars">
              <Evaluate frame={frame} stop={stop} />
              <Variables key={`${stop}:${frame}`} frame={frame} />
            </div>
          )}
        </div>
      ) : (
        <Placeholder>{status?.state === "running" ? "The program is running. It stops at a breakpoint." : stateText(status)}</Placeholder>
      )}
    </section>
  );
}

/** The stopped program's threads, or goroutines, to choose the one shown. Read again at each stop. */
function Threads() {
  const app = useApp();
  const { thread } = useStore(app.debug.store);
  const [threads, setThreads] = useState<DebugThread[]>();
  useEffect(() => {
    app.debug.threads().then((t) => setThreads(t.threads), () => setThreads([]));
  }, []);
  if (!threads || threads.length < 2) return null;
  return (
    <label class="debug-thread">
      <span class="muted">Thread</span>
      <select class="input" value={String(thread)} onChange={(e) => void app.debug.selectThread(Number(e.currentTarget.value))}>
        {threads.map((t) => (
          <option key={t.id} value={String(t.id)}>
            {visible(t.name)}
          </option>
        ))}
      </select>
    </label>
  );
}

/** An expression read once in the frame shown, and read again at each stop; Alt+F8 fills and focuses it. */
function Evaluate(p: { frame: number; stop: number }) {
  const app = useApp();
  const { evaluating } = useStore(app.debug.store);
  const [typed, setTyped] = useState("");
  const [asked, setAsked] = useState("");
  const [got, setGot] = useState<{ v?: DebugVariable; error?: string; n: number }>({ n: 0 });
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!evaluating) return;
    if (evaluating.text) setTyped(evaluating.text);
    field.current?.focus();
  }, [evaluating?.n]);
  useEffect(() => {
    if (!asked) return;
    let gone = false;
    app.debug.evaluate(p.frame, asked).then(
      (v) => !gone && setGot((g) => ({ v, n: g.n + 1 })),
      (e: Error) => !gone && setGot((g) => ({ error: e.message, n: g.n + 1 })),
    );
    return () => void (gone = true);
  }, [asked, p.frame, p.stop]);
  return (
    <div class="debug-evaluate">
      <div class="debug-row">
        <input
          ref={field}
          type="text"
          class="input"
          aria-label="Evaluate"
          placeholder="Evaluate: type an expression, then Enter"
          value={typed}
          onInput={(e) => setTyped(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") setAsked(typed.trim());
          }}
        />
        <Button small variant="link" disabledReason={asked ? undefined : "Evaluate an expression first"} onClick={() => app.debug.addWatch(asked)}>
          Watch
        </Button>
      </div>
      {asked && (
        <ul role="tree" aria-label="Result">
          <Node key={got.n} v={got.v ?? { name: asked, value: got.error ?? "Reading..." }} failed={!!got.error} />
        </ul>
      )}
    </div>
  );
}

/** A frame's watches, then its scopes, the first one open. */
function Variables(p: { frame: number }) {
  const app = useApp();
  const [scopes, setScopes] = useState<{ name: string; ref: number }[]>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    app.debug.scopes(p.frame).then((s) => setScopes(s.scopes), (e: Error) => setError(e.message));
  }, []);
  if (error) return <Placeholder>{error}</Placeholder>;
  if (!scopes) return <Placeholder>Reading the variables...</Placeholder>;
  return (
    <>
      <Watches frame={p.frame} />
      <ul role="tree" aria-label="Variables">
        {scopes.map((s, i) => (
          <Node key={s.ref} v={{ name: s.name, value: "", ref: s.ref }} open={i === 0} />
        ))}
      </ul>
    </>
  );
}

/** The watch expressions, read in the frame shown, and a field to add one. */
function Watches(p: { frame: number }) {
  const app = useApp();
  const { watches } = useStore(app.debug.store);
  const [typed, setTyped] = useState("");
  return (
    <ul role="tree" aria-label="Watches">
      {watches.map((w) => (
        <Watch key={w} frame={p.frame} expression={w} />
      ))}
      <li>
        <input
          type="text"
          class="input debug-watch-input"
          aria-label="Add a watch"
          placeholder={watches.length < maxWatches ? "Add a watch: type an expression, then Enter" : `At most ${maxWatches} watches`}
          disabled={watches.length >= maxWatches}
          value={typed}
          onInput={(e) => setTyped(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key !== "Enter") return;
            app.debug.addWatch(typed);
            setTyped("");
          }}
        />
      </li>
    </ul>
  );
}

function Watch(p: { frame: number; expression: string }) {
  const app = useApp();
  const [got, setGot] = useState<DebugVariable>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    app.debug.evaluate(p.frame, p.expression).then(setGot, (e: Error) => setError(e.message));
  }, []);
  const v = got ?? { name: p.expression, value: error ?? "Reading..." };
  return <Node v={v} remove={() => app.debug.removeWatch(p.expression)} failed={!!error} />;
}

/** One variable: its children read when it is opened, an array's a page at a time. */
function Node(p: { v: DebugVariable; open?: boolean; remove?: () => void; failed?: boolean }) {
  const app = useApp();
  const [open, setOpen] = useState(!!p.open);
  const [children, setChildren] = useState<DebugVariable[]>();
  const [error, setError] = useState<string>();
  const indexed = p.v.indexed ?? 0;
  const more = async () => {
    try {
      const start = children?.length ?? 0;
      const got = await app.debug.variables(p.v.ref!, indexed ? { start, count: page } : undefined);
      setChildren([...(children ?? []), ...got.variables]);
    } catch (e) {
      setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (open && !children && p.v.ref) void more();
  }, [open]);
  const parent = !!p.v.ref;
  return (
    <li role="treeitem" aria-expanded={parent ? open : undefined}>
      <div class="debug-row">
        <button type="button" class="debug-var" disabled={!parent} onClick={() => setOpen(!open)}>
          <span class="debug-twisty">{parent ? (open ? "▾" : "▸") : ""}</span>
          <span>{visible(p.v.name)}</span>
          {p.v.value && <span class={p.failed ? "muted" : "debug-value"}> {visible(p.v.value)}</span>}
          {p.v.type && <span class="muted"> {visible(p.v.type)}</span>}
        </button>
        {p.remove && (
          <button type="button" class="icon-btn debug-unwatch" aria-label={`Stop watching ${visible(p.v.name)}`} onClick={p.remove}>
            ×
          </button>
        )}
      </div>
      {open && parent && (
        <ul role="group">
          {error && <li class="muted">{error}</li>}
          {!children && !error && <li class="muted">Reading...</li>}
          {children?.map((c, i) => (
            // Go shows a shadowed variable under the same name, so the place keys it too.
            <Node key={`${i}:${c.name}`} v={c} />
          ))}
          {children && indexed > children.length && (
            <li>
              <Button small variant="link" onClick={() => void more()}>
                Show {Math.min(page, indexed - children.length)} more of {indexed}
              </Button>
            </li>
          )}
        </ul>
      )}
    </li>
  );
}

/** F9, F8, F7 and Shift+F8 step the stopped program from anywhere in the window. */
export function DebugKeys() {
  const app = useApp();
  useEffect(() => {
    const keys: Record<string, Step> = { F9: "continue", F8: "next", F7: "stepIn", "Shift+F8": "stepOut" };
    const down = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.altKey || e.metaKey) return;
      const how = keys[(e.shiftKey ? "Shift+" : "") + e.key];
      if (!how || app.debug.store.get().status?.state !== "stopped") return;
      e.preventDefault();
      e.stopPropagation();
      void app.debug.step(how);
    };
    window.addEventListener("keydown", down, true);
    return () => window.removeEventListener("keydown", down, true);
  }, [app]);
  return null;
}
