// A terminal on screen, and the terminal dock with its shell tabs.
import { Button, Placeholder, Tab } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useKeys } from "../app/keyLabels.ts";
import { useMenu } from "../app/bits.tsx";
import { PaneOptions } from "../dock/ToolHeader.tsx";
import { toggleDockWithFocus } from "../app/dockfocus.ts";
import { refocus } from "../controls/opener.ts";
import { lazy } from "../app/lazy.tsx";
import { memo } from "../app/memo.ts";
import { hostHas } from "../app/hostcaps.ts";
import { OwnerButton } from "../app/owner.tsx";
import { shellTitles } from "./shells.ts";
import { useEffect } from "preact/hooks";

/**
 * A terminal. Its code, with xterm.js, loads the first time one shows. Its
 * props are its id and names, so a session tab drawn again for the tool its
 * session runs does not draw it.
 */
export const TerminalView = memo(lazy(() => import("./Terminal.tsx").then((m) => m.TerminalView), "Loading terminal..."));

export function Dock() {
  const keys = useKeys();
  const app = useApp();
  const { dockTerms, dockActive } = useAppPick("dockTerms", "dockActive", "conn");
  const menu = useMenu();
  const close = (id: string) => void app.closeShell(id).then(() => refocus(".dock [role=tab][aria-selected=true]", ".dock-head > button"));
  const active = dockTerms.find((t) => t.id === dockActive) ?? dockTerms[0];
  const titles = shellTitles(dockTerms);
  // What each of its shells offers once its process ends, shown or not, as its
  // end is said either way. A device that only watches can do neither.
  useEffect(() => {
    app.nextStep = (id) =>
      app.whyReadOnly || !app.state.dockTerms.some((t) => t.id === id)
        ? undefined
        : app.desk.runs.ranIn(id)
          ? { said: "Rerun runs it again.", label: "Rerun", run: () => void app.desk.runs.again(id) }
          : { said: "New shell opens another.", label: "New shell", run: () => void app.openShell() };
  }, []);
  const closeOthers = (keep: string) => {
    app.store.set({ dockActive: keep });
    for (const t of dockTerms) if (t.id !== keep) close(t.id);
  };
  return (
    <section class="dock" aria-label="Terminal">
      {menu.node}
      <div class="dock-head">
        <h2>Terminal</h2>
        <div class="tabs" role="tablist" aria-label="Terminals">
          {dockTerms.map((t) => (
            <Tab
              key={t.id}
              title={titles.get(t.id) ?? t.title}
              selected={t.id === active?.id}
              id={`shell-tab-${t.id}`}
              controls="shell-panel"
              focusedGroup
              onSelect={() => app.store.set({ dockActive: t.id })}
              onClose={() => close(t.id)}
              onMenu={(e) =>
                menu.open(e, [
                  { label: "Close shell", run: () => close(t.id) },
                  ...(hostHas(app, "renameShell") ? [{ label: "Rename shell...", owner: true, disabled: !!app.whyReadOnly, run: () => app.askRenameShell(t.id) }] : []),
                  { label: "Close other shells", disabled: dockTerms.length < 2, run: () => closeOthers(t.id) },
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
        <PaneOptions />
        <button type="button" class="icon-btn" aria-label={`Hide terminal (${keys("dock")})`} onClick={() => void toggleDockWithFocus(app)}>
          ×
        </button>
      </div>
      {active ? (
        <div class="shell-panel" id="shell-panel" role="tabpanel" aria-labelledby={`shell-tab-${active.id}`}>
          <TerminalView key={active.id} id={active.id} kind="shell" name={titles.get(active.id) ?? active.title} />
        </div>
      ) : (
        <Placeholder>No shell is open.</Placeholder>
      )}
    </section>
  );
}
