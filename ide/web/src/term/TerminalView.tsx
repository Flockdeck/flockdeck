// A terminal on screen, and the terminal dock with its shell tabs.
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import { Button, Placeholder, Tab } from "../controls/index.ts";
import { useApp, useAppState, useEpoch, useKeys } from "../app/ctx.ts";
import { Loading, copyOrSay, pasteOrSay, useMenu, type MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { refocus, toggleDockWithFocus } from "../app/dockfocus.ts";
import { terminal, type Held } from "./terminals.ts";

/** What the terminal menu needs of the app and of the terminal. */
type TerminalMenuApp = Pick<Controller, "readOnly" | "say">;
type TerminalMenuTerm = { term: Pick<Held["term"], "getSelection" | "paste" | "selectAll" | "clear" | "focus"> };

/** Copy, paste, select all and clear for a terminal. */
export function terminalItems(app: TerminalMenuApp, t: TerminalMenuTerm): MenuItem[] {
  const text = t.term.getSelection();
  const say = (s: string) => app.say(s);
  return [
    { label: "Copy", disabled: !text, run: () => void copyOrSay(text, say) },
    {
      label: "Paste",
      disabled: app.readOnly,
      run: () =>
        pasteOrSay((data) => {
          t.term.paste(data);
          t.term.focus();
        }, say),
    },
    {
      label: "Select all",
      separated: true,
      run: () => {
        t.term.selectAll();
        t.term.focus();
      },
    },
    { label: "Clear", hint: "this window only", run: () => t.term.clear() },
  ];
}

export function TerminalView(p: { id: string; kind: "claude" | "shell" }) {
  const app = useApp();
  const menu = useMenu();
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
    <div class={"term term-" + p.kind} data-terminal={p.id} onContextMenu={(e) => everConnected && menu.open(e, terminalItems(app, terminal(app, p.id, p.kind)))}>
      {error && <Placeholder>{error}</Placeholder>}
      {!ready && !error && <Loading text={p.kind === "claude" ? "Loading terminal..." : "Starting shell..."} />}
      <div class="term-box" ref={box} />
      {menu.node}
    </div>
  );
}

export function Dock(p: { children?: ComponentChildren }) {
  const keys = useKeys();
  const app = useApp();
  const { dockTerms, dockActive } = useAppState();
  const menu = useMenu();
  const close = (id: string) => void app.closeShell(id).then(() => refocus(".dock [role=tab][aria-selected=true]", ".dock-head > button"));
  const active = dockTerms.find((t) => t.id === dockActive) ?? dockTerms[0];
  return (
    <section class="dock" aria-label="Terminal">
      {p.children}
      {menu.node}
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
              onClose={() => close(t.id)}
              onMenu={(e) =>
                menu.open(e, [
                  { label: "Close shell", run: () => close(t.id) },
                  { label: "New shell", disabled: !!app.whyReadOnly, run: () => void app.openShell() },
                ])
              }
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
