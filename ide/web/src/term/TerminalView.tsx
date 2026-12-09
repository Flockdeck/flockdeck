// A terminal on screen, and the terminal dock with its shell tabs.
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import { Button, Placeholder, Tab } from "../controls/index.ts";
import { useApp, useAppState, useEpoch, useKeys } from "../app/ctx.ts";
import { Loading } from "../app/bits.tsx";
import { refocus, toggleDockWithFocus } from "../app/dockfocus.ts";
import { terminal } from "./terminals.ts";

export function TerminalView(p: { id: string; kind: "claude" | "shell" }) {
  const app = useApp();
  const { conn, everConnected } = useAppState();
  const box = useRef<HTMLDivElement>(null);
  const [error, setError] = useState<string>();
  const [ready, setReady] = useState(false);
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected) return;
    const t = terminal(app, p.id, p.kind);
    setReady(false);
    const off = t.onError(setError);
    const offReady = t.onReady(() => setReady(true));
    const unmount = t.mount(box.current!);
    return () => {
      off();
      offReady();
      unmount();
    };
  }, [p.id, epoch, everConnected]);

  return (
    <div class={"term term-" + p.kind} data-terminal={p.id}>
      {error && <Placeholder>{error}</Placeholder>}
      {!ready && !error && <Loading text={p.kind === "claude" ? "Loading terminal..." : "Starting shell..."} />}
      <div class="term-box" ref={box} />
    </div>
  );
}

export function Dock(p: { children?: ComponentChildren }) {
  const keys = useKeys();
  const app = useApp();
  const { dockTerms, dockActive } = useAppState();
  const active = dockTerms.find((t) => t.id === dockActive) ?? dockTerms[0];
  return (
    <section class="dock" aria-label="Terminal">
      {p.children}
      <div class="dock-head">
        <h2>Terminal</h2>
        <div class="tabs" role="tablist">
          {dockTerms.map((t) => (
            <Tab
              key={t.id}
              title={t.title}
              selected={t.id === active?.id}
              focusedGroup
              onSelect={() => app.store.set({ dockActive: t.id })}
              onClose={() => void app.closeShell(t.id).then(() => refocus(".dock [role=tab][aria-selected=true]", ".dock-head > button"))}
            />
          ))}
        </div>
        <Button small disabledReason={app.whyReadOnly} onClick={() => void app.openShell()}>
          New shell
        </Button>
        <span class="grow" />
        <Button small variant="link" onClick={() => app.store.set({ command: { chip: "Everything", find: true } })}>
          Find in terminal
        </Button>
        <button type="button" class="icon-btn" aria-label={`Hide terminal (${keys("dock")})`} onClick={() => void toggleDockWithFocus(app)}>
          ×
        </button>
      </div>
      {active ? <TerminalView key={active.id} id={active.id} kind="shell" /> : <Placeholder>No shell is open.</Placeholder>}
    </section>
  );
}
