// The stripe of tool window buttons, and the tool window it opens.
import { useEffect, useRef } from "preact/hooks";
import { StripeButton } from "../controls/index.ts";
import { Splitter } from "./bits.tsx";
import { useApp, useAppPick, useKeys } from "./ctx.ts";
import { toggleDockWithFocus } from "./dockfocus.ts";
import { isSmall } from "./layout.ts";
import { useSelect } from "./store.ts";
import { ChangesTool } from "../changes/Changes.tsx";
import { FileTree } from "../files/Tree.tsx";
import { NeedsYou, SessionsTool } from "../sessions/Sessions.tsx";
import { waiting } from "../sessions/model.ts";
import { TeamTool } from "../team/TeamTab.tsx";
import { ReviewTool } from "../review/Review.tsx";
import { StructureTool } from "../structure/Structure.tsx";
import { usableButton } from "../controls/opener.ts";

// The tool window's width in px until it is dragged.
const toolWidths = { medium: 220, review: 300, sessions: 320, other: 262 };

export function Stripe() {
  const app = useApp();
  const { tool, dockOpen, dockView } = useAppPick("tool", "dockOpen", "dockView", "layout");
  // The count, not the sessions: most session events leave it as it was.
  const count = useSelect(app.store, (s) => (s.projectId ? waiting(s.sessions ?? []).length : 0));
  const keys = useKeys();
  const front = app.activeTab()?.kind;
  return (
    <nav class="stripe-bar" aria-label="Tool windows">
      <StripeButton icon="files" name="Files" shortcut={keys("files")} active={tool === "files"} onClick={() => app.showTool("files")} />
      <StripeButton
        icon="sessions"
        name="Sessions"
        shortcut={keys("sessions")}
        badge={count || undefined}
        active={tool === "sessions" || tool === "needs"}
        onClick={() => app.showTool("sessions")}
      />
      <StripeButton icon="changes" name="Changes" shortcut={keys("changes")} active={tool === "changes" || tool === "review"} onClick={() => app.showTool("changes")} />
      <StripeButton icon="trees" name="Worktrees" shortcut={keys("worktrees")} active={front === "trees"} onClick={() => app.open({ kind: "trees" })} />
      <StripeButton icon="team" name="Team" shortcut={keys("team")} active={front === "team" || tool === "team"} onClick={() => app.showTeam()} />
      <StripeButton icon="structure" name="Structure" shortcut={keys("structure")} active={tool === "structure"} onClick={() => app.showTool("structure")} />
      <span class="grow" />
      <StripeButton icon="settings" name="Settings" active={front === "settings"} onClick={() => app.openSettings()} />
      <StripeButton icon="problems" name="Problems" shortcut={keys("problems")} active={dockOpen && dockView === "problems"} onClick={() => app.toggleDockView("problems")} />
      <StripeButton
        icon="todo"
        name="TODO"
        active={dockOpen && dockView === "todo"}
        onClick={() => app.toggleDockView("todo")}
      />
      <StripeButton icon="bookmarks" name="Bookmarks" active={dockOpen && dockView === "bookmarks"} onClick={() => app.toggleDockView("bookmarks")} />
      {!app.watchOnly && (
        <StripeButton
          icon="tests"
          name="Tests"
          active={dockOpen && dockView === "tests"}
          onClick={() => app.toggleDockView("tests")}
        />
      )}
      {!app.watchOnly && (
        <StripeButton
          icon="debug"
          name="Debug"
          active={dockOpen && dockView === "debug"}
          onClick={() => app.toggleDockView("debug")}
        />
      )}
      <StripeButton icon="terminal" name="Terminal" shortcut={keys("dock")} active={dockOpen && dockView === "terminal"} onClick={() => void toggleDockWithFocus(app)} />
    </nav>
  );
}

export function ToolWindow() {
  const app = useApp();
  const { tool, toolWidth, width } = useAppPick("tool", "toolWidth", "width");
  const box = useRef<HTMLElement>(null);
  const narrow = isSmall(width);
  useEffect(() => {
    if (!narrow || !tool) return;
    // Over the editor: focus moves in, a click outside closes it.
    const opener = document.activeElement as HTMLElement | null;
    box.current?.querySelector<HTMLElement>(usableButton)?.focus();
    const outside = (e: Event) => {
      const t = e.target as Element;
      if (!box.current?.contains(t) && !t.closest(".stripe-bar, .dialog, .menu")) app.store.set({ tool: undefined });
    };
    document.addEventListener("pointerdown", outside, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      opener?.focus();
    };
  }, [narrow, tool]);
  if (!tool) return null;
  const auto = width === "medium" ? toolWidths.medium : tool === "changes" || tool === "review" ? toolWidths.review : tool === "sessions" ? toolWidths.sessions : toolWidths.other;
  const px = toolWidth ?? auto;
  return (
    <aside class={narrow ? "tool is-over" : "tool"} style={{ width: `${px}px` }} ref={box}>
      {tool === "files" && <FileTree />}
      {tool === "sessions" && <SessionsTool />}
      {tool === "needs" && <NeedsYou />}
      {tool === "changes" && <ChangesTool />}
      {tool === "review" && <ReviewTool />}
      {tool === "team" && <TeamTool />}
      {tool === "structure" && <StructureTool />}
      {!narrow && (
        <Splitter
          inside
          axis="x"
          label="Tool window width"
          now={px}
          min={0}
          max={innerWidth}
          onDrag={(d) => app.setSizes({ toolWidth: (app.state.toolWidth ?? auto) + d })}
          onReset={() => app.setSizes({ toolWidth: undefined })}
        />
      )}
    </aside>
  );
}
