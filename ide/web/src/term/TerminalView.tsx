// A terminal on screen, and the terminal dock with its shell tabs.
import type { ComponentChildren } from "preact";
import { Button, Placeholder, Tab } from "../controls/index.ts";
import { useApp, useAppPick, useKeys } from "../app/ctx.ts";
import { useMenu } from "../app/bits.tsx";
import { toggleDockWithFocus } from "../app/dockfocus.ts";
import { refocus } from "../controls/opener.ts";
import { lazy } from "../app/lazy.tsx";
import { OwnerButton } from "../app/owner.tsx";

/** A terminal. Its code, with xterm.js, loads the first time one shows. */
export const TerminalView = lazy(() => import("./Terminal.tsx").then((m) => m.TerminalView), "Loading terminal...");

export function Dock(p: { children?: ComponentChildren }) {
  const keys = useKeys();
  const app = useApp();
  const { dockTerms, dockActive } = useAppPick("dockTerms", "dockActive", "conn");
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
                  { label: "New shell", owner: true, disabled: !!app.whyReadOnly, run: () => void app.openShell() },
                ])
              }
            />
          ))}
        </div>
        <OwnerButton small onClick={() => void app.openShell()}>
          New shell
        </OwnerButton>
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
