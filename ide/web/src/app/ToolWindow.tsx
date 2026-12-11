// The stripe of pane buttons. Each shows or hides its pane wherever the pane lives.
import { StripeButton } from "../controls/index.ts";
import { useApp, useAppPick, useKeys } from "./ctx.ts";
import { toggleDockWithFocus } from "./dockfocus.ts";
import { useSelect } from "./store.ts";
import { waiting } from "../sessions/model.ts";

export function Stripe() {
  const app = useApp();
  const { dockView } = useAppPick("panes", "dockView", "layout");
  const on = (p: Parameters<typeof app.paneShown>[0]) => app.paneShown(p);
  // The count, not the sessions: most session events leave it as it was.
  const count = useSelect(app.store, (s) => (s.projectId ? waiting(s.sessions ?? []).length : 0));
  const keys = useKeys();
  const front = app.activeTab()?.kind;
  return (
    <nav class="stripe-bar" aria-label="Tool windows">
      <StripeButton icon="files" name="Files" shortcut={keys("files")} active={on("files")} onClick={() => app.showTool("files")} />
      <StripeButton
        icon="sessions"
        name="Sessions"
        shortcut={keys("sessions")}
        badge={count || undefined}
        active={on("sessions") || on("needs")}
        onClick={() => app.showTool("sessions")}
      />
      <StripeButton icon="changes" name="Changes" shortcut={keys("changes")} active={on("changes") || on("review")} onClick={() => app.showTool("changes")} />
      <StripeButton icon="trees" name="Worktrees" shortcut={keys("worktrees")} active={on("trees")} onClick={() => app.open({ kind: "trees" })} />
      <StripeButton icon="team" name="Team" shortcut={keys("team")} active={front === "team" || on("team")} onClick={() => app.showTeam()} />
      <StripeButton icon="structure" name="Structure" shortcut={keys("structure")} active={on("structure")} onClick={() => app.showTool("structure")} />
      <span class="grow" />
      <StripeButton icon="settings" name="Settings" active={on("settings")} onClick={() => app.openSettings()} />
      <StripeButton icon="problems" name="Problems" shortcut={keys("problems")} active={on("results") && dockView === "problems"} onClick={() => app.toggleDockView("problems")} />
      <StripeButton
        icon="todo"
        name="TODO"
        active={on("results") && dockView === "todo"}
        onClick={() => app.toggleDockView("todo")}
      />
      <StripeButton icon="bookmarks" name="Bookmarks" active={on("results") && dockView === "bookmarks"} onClick={() => app.toggleDockView("bookmarks")} />
      {!app.watchOnly && (
        <StripeButton
          icon="tests"
          name="Tests"
          active={on("tests")}
          onClick={() => app.toggleDockView("tests")}
        />
      )}
      {!app.watchOnly && (
        <StripeButton
          icon="debug"
          name="Debug"
          active={on("debug")}
          onClick={() => app.toggleDockView("debug")}
        />
      )}
      <StripeButton icon="terminal" name="Terminal" shortcut={keys("dock")} active={on("terminal")} onClick={() => void toggleDockWithFocus(app)} />
    </nav>
  );
}
