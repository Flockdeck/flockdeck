// The head of a dock view: its title, what the view puts beside it, a way
// back to the terminal, and the button that hides the dock.
import type { ComponentChildren } from "preact";
import { Button } from "../controls/index.ts";
import { useApp } from "./ctx.ts";

export function DockHead(p: { title: ComponentChildren; hide: string; terminal?: boolean; children?: ComponentChildren }) {
  const app = useApp();
  return (
    <div class="dock-head">
      <h2>{p.title}</h2>
      {p.children}
      {p.terminal && (
        <Button small variant="link" onClick={() => app.store.set({ dockView: "terminal" })}>
          Terminal
        </Button>
      )}
      <span class="grow" />
      <button type="button" class="icon-btn" aria-label={p.hide} onClick={() => app.setSizes({ dockOpen: false })}>
        ×
      </button>
    </div>
  );
}
