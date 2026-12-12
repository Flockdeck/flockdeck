// The head of a tool window, and the Options button a pane has in its head.
import type { ComponentChildren } from "preact";
import { useContext } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { useMenu } from "../app/bits.tsx";
import { PaneContext, paneMenu } from "./Options.tsx";
import { paneNames } from "./model.ts";

export function ToolHeader(p: { title: string; children?: ComponentChildren }) {
  return (
    <div class="tool-head">
      <h2>{p.title}</h2>
      {p.children}
      <PaneOptions />
    </div>
  );
}

/** A pane's Options button, in its head: Move to, Hide and Reset layout. Nothing outside a pane. */
export function PaneOptions() {
  const app = useApp();
  const pane = useContext(PaneContext);
  const menu = useMenu();
  if (!pane || !app) return null;
  return (
    <>
      <button type="button" class="icon-btn pane-options" aria-label={`Options for ${paneNames[pane]}`} aria-haspopup="menu" aria-expanded={menu.isOpen} title="Move to, hide or reset" onClick={(e) => menu.open(e, paneMenu(app, pane))}>
        ⋮
      </button>
      {menu.node}
    </>
  );
}
