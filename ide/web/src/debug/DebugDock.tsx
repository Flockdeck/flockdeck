// The dock's Debug view: the step bar, the stopped program's threads and the
// shown thread's frames, then for the frame shown Evaluate, the watches and
// the variables, each expanded only when clicked. Names and values come from
// the program, so control and bidirectional characters in them are shown,
// not obeyed.
import { useEffect, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import type { DebugThread, DebugVariable } from "../../../proto/ts/proto.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { bindingOf, changedOn, comboLabel, editorKey } from "../settings/model.ts";
import { useStore } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { visible } from "../app/text.ts";
import { useRoving } from "../app/roving.ts";
import { listKeyDown, treeKeyDown } from "../app/arrows.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { focusNearWhenGone } from "../controls/opener.ts";
import { debugSteps, frameLine, maxWatches, stateText } from "./debug.ts";
import { DockHead } from "../app/DockHead.tsx";
import { copyItem, useMenu } from "../app/bits.tsx";
import { baseOf } from "../files/paths.ts";
import { errorText } from "../app/errors.ts";

/** A page of an array or slice's elements. */
const page = 100;

export function DebugDock() {
  const app = useApp();
  const { runs, settings } = useAppPick("runs", "settings");
  const runToKey = comboLabel(bindingOf("runToCursor", changedOn(settings)), isMac());
  const breakKey = comboLabel(editorKey("toggleBreakpoint"), isMac());
  const { status, frame, stop, breakpoints, frames } = useStore(app.desk.debug.store);
  const set = breakpointCount(breakpoints);
  const name = runs.find((r) => r.id === status?.run)?.name;
  const stopped = status?.state === "stopped";
  const live = !!status && status.state !== "ended";
  const notStopped = stopped ? undefined : "The program is not stopped";
  return (
    <section class="dock" aria-label="Debug">
      <DockHead title={name ? `Debug: ${name}` : "Debug"} hide="Hide debug" terminal>
        <div class="debug-steps" role="toolbar" aria-label="Step">
          {debugSteps.map((s) => (
            <Button key={s.how} small shortcut={s.key} disabledReason={notStopped} onClick={() => void app.desk.debug.step(s.how)}>
              {s.text}
            </Button>
          ))}
          <Button small shortcut={runToKey} disabledReason={notStopped} onClick={() => void app.desk.debug.runToCursor()}>
            Run to cursor
          </Button>
          <Button small label="Pause" disabledReason={status?.state === "running" ? undefined : "The program is not running"} onClick={() => void app.desk.debug.pause()}>
            Pause
          </Button>
          <Button small variant="danger" disabledReason={live ? undefined : "Nothing is being debugged"} onClick={() => void app.desk.debug.stop()}>
            Stop
          </Button>
        </div>
        <span class="debug-state muted" role="status">
          {stateText(status)}
        </span>
      </DockHead>
      {stopped ? (
        <div class="debug-body">
          <div class="debug-frames">
            <Threads key={stop} />
            <Frames />
            <Breakpoints />
          </div>
          {frame !== undefined && (
            <div class="debug-vars">
              <Evaluate frame={frame} stop={stop} />
              <Variables key={`${stop}:${frame}`} frame={frame} stop={stop} top={frame === frames[0]?.id} />
            </div>
          )}
        </div>
      ) : (
        // Before it stops: the breakpoints it will stop at, and the watches it will read.
        <div class="debug-body">
          <div class="debug-frames">
            <Breakpoints />
          </div>
          <div class="debug-vars">
            <Placeholder>
              {status?.state === "running" ? runningText(set, breakKey) : !live && set === 0 ? `${stateText(status)} ${noBreakpointsText(breakKey)}` : stateText(status)}
            </Placeholder>
            {!status && (
              <div class="actions">
                <Button small onClick={() => app.open({ kind: "runs" })}>
                  Run configurations
                </Button>
              </div>
            )}
            <Watches />
          </div>
        </div>
      )}
    </section>
  );
}

/** The shown thread's frames: one Tab stop, Up and Down moving through them. */
function Frames() {
  const app = useApp();
  const { frames, frame } = useStore(app.desk.debug.store);
  const framesBox = useRef<HTMLUListElement>(null);
  useRoving(framesBox, ".debug-frame");
  // A frame, or the whole stack, copied as text to paste into a note or a session.
  const items = (f: (typeof frames)[number]) => [
    copyItem("Copy frame", frameLine(f), (t) => app.say(t)),
    { ...copyItem("Copy stack", frames.map(frameLine).join("\n"), (t) => app.say(t)), separated: false },
  ];
  const menu = useMenu();
  menu.offer(() => {
    const f = frames.find((x) => String(x.id) === menu.inHand());
    return f && { what: visible(f.name), items: items(f) };
  });
  return (
    <ul aria-label="Frames" ref={framesBox} onFocusIn={menu.hold}>
      {menu.node}
      {frames.map((f) => (
        <li key={f.id} data-menu-key={String(f.id)} onContextMenu={(e) => menu.open(e, items(f))}>
          <button
            type="button"
            class={f.id === frame ? "debug-frame on" : "debug-frame"}
            data-key={String(f.id)}
            aria-current={f.id === frame ? "true" : undefined}
            onKeyDown={(e) => listKeyDown(e, framesBox.current, ".debug-frame")}
            onClick={() => app.desk.debug.selectFrame(f.id)}
          >
            <span>{visible(f.name)}</span>
            <span class="muted">
              {visible(f.path || f.source || "")}:{f.line}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/** The stopped program's threads, or goroutines, to choose the one shown. Read again at each stop. */
function Threads() {
  const app = useApp();
  const { thread } = useStore(app.desk.debug.store);
  const [threads, setThreads] = useState<DebugThread[]>();
  useEffect(() => {
    app.desk.debug.threads().then((t) => setThreads(t.threads), () => setThreads([]));
  }, []);
  if (!threads || threads.length < 2) return null;
  return (
    <label class="debug-thread">
      <span class="muted">Thread</span>
      <select class="input" value={String(thread)} onChange={(e) => void app.desk.debug.selectThread(Number(e.currentTarget.value))}>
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
  const { evaluating } = useStore(app.desk.debug.store);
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
    app.desk.debug.evaluate(p.frame, asked).then(
      (v) => !gone && setGot((g) => ({ v, n: g.n + 1 })),
      (e: unknown) => !gone && setGot((g) => ({ error: errorText(e, app.machine), n: g.n + 1 })),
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
        <Button small variant="link" disabledReason={asked ? undefined : "Evaluate an expression first"} onClick={() => app.desk.debug.addWatch(asked)}>
          Watch
        </Button>
      </div>
      {asked && (
        <VarTree label="Result">
          <Node key={got.n} v={got.v ?? { name: asked, value: got.error ?? "Reading..." }} failed={!!got.error} />
        </VarTree>
      )}
    </div>
  );
}

/**
 * A frame's watches, then its scopes, the first one open. Memo, as are its
 * nodes: the dock redraws with each change to the debugger's store, and an
 * opened array can show hundreds of variables.
 */
const Variables = memo(function Variables(p: { frame: number; stop: number; top: boolean }) {
  const app = useApp();
  const [scopes, setScopes] = useState<{ name: string; ref: number }[]>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    app.desk.debug.scopes(p.frame).then((s) => setScopes(s.scopes), (e: unknown) => setError(errorText(e, app.machine)));
  }, []);
  if (error) return <Placeholder>{error}</Placeholder>;
  if (!scopes) return <Placeholder>Reading the variables...</Placeholder>;
  return (
    <>
      <Watches frame={p.frame} stop={p.stop} top={p.top} />
      <VarTree label="Variables">
        {scopes.map((s, i) => (
          <Node key={s.ref} v={{ name: s.name, value: "", ref: s.ref }} open={i === 0} />
        ))}
      </VarTree>
    </>
  );
});

/** How many breakpoints the project has, in all its files. */
export const breakpointCount = (bps: Record<string, readonly unknown[]>) => Object.values(bps).reduce((n, list) => n + list.length, 0);

/** How to set a breakpoint, with the key that does it. */
export const noBreakpointsText = (key: string) => `No breakpoints are set. Click beside a line number, or press ${key} on a line, to set one.`;

/** What the dock says while the program runs: where it will stop, if anywhere. */
export function runningText(set: number, key: string): string {
  if (set === 0) return `The program is running. ${noBreakpointsText(key)} Until then it stops only when paused.`;
  return `The program is running. It stops at ${set === 1 ? "its breakpoint" : `one of its ${set} breakpoints`}.`;
}

/** The project's breakpoints, each opening its line, and each removed with Delete or its ×. */
function Breakpoints() {
  const app = useApp();
  useAppPick("checkout", "conn");
  const { breakpoints } = useStore(app.desk.debug.store);
  const list = Object.entries(breakpoints).flatMap(([path, bps]) => bps.map((b) => ({ path, ...b })));
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".debug-frame");
  if (list.length === 0) return null;
  const remove = (path: string, line: number) => void app.attempt(() => app.desk.debug.removeBreakpoint(path, line));
  return (
    <section aria-label="Breakpoints">
      <h3 class="debug-heading">Breakpoints ({list.length})</h3>
      <ul ref={box}>
        {list.map((b) => {
          const name = `${visible(baseOf(b.path))}:${b.line}`;
          const how = b.condition ? `if ${visible(b.condition)}` : b.log ? `logs ${visible(b.log)}` : b.hits ? `after ${visible(b.hits)} hits` : "";
          return (
            <li key={`${b.path}:${b.line}`} class="debug-row">
              <button
                type="button"
                class="debug-frame"
                data-key={`${b.path}:${b.line}`}
                title={visible(b.path)}
                aria-keyshortcuts={app.readOnly ? undefined : "Delete"}
                onKeyDown={(e) => {
                  if (e.key === "Delete" && !app.readOnly) return (e.preventDefault(), focusNearWhenGone(e.currentTarget.closest("li"), ".debug-frame"), remove(b.path, b.line));
                  listKeyDown(e, box.current, ".debug-frame");
                }}
                onClick={() => app.open({ kind: "file", path: b.path, checkout: app.state.checkout ?? "", line: b.line })}
              >
                <span>{name}</span>
                {how && <span class="muted">{how}</span>}
              </button>
              {!app.readOnly && (
                // Delete on the row does the same from the keyboard, so this is not a Tab stop of its own.
                <button type="button" class="icon-btn debug-unwatch" tabIndex={-1} aria-label={`Remove the breakpoint at ${name}`} onClick={() => remove(b.path, b.line)}>
                  ×
                </button>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** The watch expressions, read in the frame shown, and a field to add one. With no frame, they wait for the next stop. */
function Watches(p: { frame?: number; stop?: number; top?: boolean }) {
  const app = useApp();
  const { watches } = useStore(app.desk.debug.store);
  const [typed, setTyped] = useState("");
  return (
    <>
      <VarTree label="Watches">
        {watches.map((w) =>
          p.frame === undefined ? (
            <Node key={w} v={{ name: w, value: "Read when the program stops" }} failed remove={() => app.desk.debug.removeWatch(w)} />
          ) : (
            <Watch key={w} frame={p.frame} stop={p.stop ?? 0} top={!!p.top} expression={w} />
          ),
        )}
      </VarTree>
      <div class="debug-watch-add">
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
            app.desk.debug.addWatch(typed);
            setTyped("");
          }}
        />
      </div>
    </>
  );
}

/**
 * Variables, watches or a result: one Tab stop, the arrow keys moving round
 * it, Right opening an item and Left closing it or going to the one above.
 */
function VarTree(p: { label: string; children: ComponentChildren }) {
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".debug-var");
  return (
    <ul class="debug-tree" aria-label={p.label} ref={box}>
      {p.children}
    </ul>
  );
}

/** A watch read in the frame shown. In the top frame, a value that changed since the last stop is marked. */
const Watch = memo(function Watch(p: { frame: number; stop: number; top: boolean; expression: string }) {
  const app = useApp();
  const [got, setGot] = useState<DebugVariable>();
  const [changed, setChanged] = useState(false);
  const [error, setError] = useState<string>();
  useEffect(() => {
    app.desk.debug.evaluate(p.frame, p.expression).then((v) => {
      setGot(v);
      if (p.top) setChanged(app.desk.debug.watchChanged(p.expression, p.stop, v.value));
    }, (e: unknown) => setError(errorText(e, app.machine)));
  }, []);
  const v = got ?? { name: p.expression, value: error ?? "Reading..." };
  return <Node v={v} remove={() => app.desk.debug.removeWatch(p.expression)} failed={!!error} changed={changed} />;
});

/** One variable: its children read when it is opened, an array's a page at a time. */
// The function has its own name, as a named function's name within it is
// the function, and a child must be the memo.
const Node = memo(function VariableNode(p: { v: DebugVariable; open?: boolean; remove?: () => void; failed?: boolean; container?: number; changed?: boolean }) {
  const app = useApp();
  const [open, setOpen] = useState(!!p.open);
  // The value set from here, which the variable shows until it is read again.
  const [set, setSet] = useState<DebugVariable>();
  const v = set ?? p.v;
  const settable = p.container !== undefined && !p.v.ref && !app.readOnly;
  const askValue = () =>
    app.store.set({
      dialog: {
        kind: "rename",
        title: `Set ${visible(p.v.name)}`,
        value: v.value,
        label: "Value",
        action: "Set",
        run: async (value) => setSet(await app.desk.debug.setVariable(p.container!, p.v.name, value)),
      },
    });
  const [children, setChildren] = useState<DebugVariable[]>();
  const [error, setError] = useState<string>();
  const indexed = p.v.indexed ?? 0;
  const more = async () => {
    try {
      const start = children?.length ?? 0;
      const got = await app.desk.debug.variables(p.v.ref!, indexed ? { start, count: page } : undefined);
      setChildren([...(children ?? []), ...got.variables]);
    } catch (e) {
      setError(errorText(e, app.machine));
    }
  };
  useEffect(() => {
    if (open && !children && p.v.ref) void more();
  }, [open]);
  const parent = !!p.v.ref;
  return (
    <li>
      <div class="debug-row">
        <button
          type="button"
          class="debug-var"
          data-key={`${p.v.name}:${p.v.ref ?? ""}`}
          aria-expanded={parent ? open : undefined}
          aria-keyshortcuts={p.remove ? "Delete" : settable ? "F2" : undefined}
          onClick={() => parent && setOpen(!open)}
          onKeyDown={(e) => {
            if (e.key === "Delete" && p.remove) return (e.preventDefault(), focusNearWhenGone(e.currentTarget.closest("li"), ".debug-var"), p.remove());
            if (e.key === "F2" && settable) return (e.preventDefault(), askValue());
            treeKeyDown(e, (e.currentTarget as HTMLElement).closest(".debug-tree"), ".debug-var", { parent, open, toggle: () => setOpen(!open) });
          }}
        >
          <span class="debug-twisty" aria-hidden="true">{parent ? (open ? "▾" : "▸") : ""}</span>
          <span>{visible(p.v.name)}</span>
          {v.value && <span class={p.failed ? "muted" : p.changed ? "debug-value is-changed" : "debug-value"}> {visible(v.value)}</span>}
          {p.changed && <span class="sr"> (changed since the last stop)</span>}
          {v.type && <span class="muted"> {visible(v.type)}</span>}
        </button>
        {settable && (
          // F2 on the variable does the same from the keyboard, so this is not a Tab stop of its own.
          <button type="button" class="icon-btn debug-unwatch" tabIndex={-1} aria-label={`Set ${visible(p.v.name)}`} title="Set value (F2)" onClick={askValue}>
            ✎
          </button>
        )}
        {p.remove && (
          // Delete on the watch does the same from the keyboard, so this is not a Tab stop of its own.
          <button type="button" class="icon-btn debug-unwatch" tabIndex={-1} aria-label={`Stop watching ${visible(p.v.name)}`} onClick={p.remove}>
            ×
          </button>
        )}
      </div>
      {open && parent && (
        <ul>
          {error && <li class="muted">{error}</li>}
          {!children && !error && <li class="muted">Reading...</li>}
          {children?.map((c, i) => (
            // Go shows a shadowed variable under the same name, so the place keys it too.
            <Node key={`${i}:${c.name}`} v={c} container={p.v.ref} />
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
});
