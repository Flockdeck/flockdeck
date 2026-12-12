// The head of a bottom pane: its title, what the view puts beside it, a way
// to the terminal, its Options, and the button that hides it.
import type { ComponentChildren } from "preact";
import { useContext } from "preact/hooks";
import { Button } from "../controls/index.ts";
import { useApp } from "./ctx.ts";
import { PaneOptions } from "../dock/ToolHeader.tsx";
import { PaneContext } from "../dock/Options.tsx";

export function DockHead(p: { title: ComponentChildren; hide: string; terminal?: boolean; children?: ComponentChildren }) {
  const app = useApp();
  const pane = useContext(PaneContext);
  return (
    <div class="dock-head">
      <h2>{p.title}</h2>
      {p.children}
      {p.terminal && (
        <Button small variant="link" onClick={() => app.showPane("terminal")}>
          Terminal
        </Button>
      )}
      <span class="grow" />
      <PaneOptions />
      <button type="button" class="icon-btn" aria-label={p.hide} onClick={() => pane && app.hidePane(pane)}>
        ×
      </button>
    </div>
  );
}
