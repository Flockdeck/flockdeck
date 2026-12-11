// Where focus goes when the terminal dock or a tool window is shown or hidden
// from the keyboard: into it, and back out to where it was.
import type { Controller } from "./controller.ts";
import { focusable } from "../controls/Surfaces.tsx";

interface Target {
  isConnected: boolean;
  focus(): void;
}

/** The element to give focus back to: the one that had it, if it is still on the page, else the fallback. */
export function restoreTarget<T extends Target>(before: T | null | undefined, fallback: T | null | undefined): T | undefined {
  if (before?.isConnected) return before;
  return fallback?.isConnected ? fallback : undefined;
}

/**
 * Moves the focus to the results dock's chosen tab once it is drawn, for an
 * action that shows the dock from somewhere the focus would otherwise go back
 * to, as the search box does when it closes. Two frames: the search box puts
 * the focus back in the first.
 */
export function focusResultsSoon(): void {
  requestAnimationFrame(() =>
    requestAnimationFrame(() => document.querySelector<HTMLElement>('.dock [role="tablist"] [role="tab"][aria-selected="true"]')?.focus()),
  );
}

/**
 * After the control in use has gone from the page or been disabled, which drops
 * the focus on the body, gives it to the first of these that can take it. Waits
 * a frame, so that the page has been redrawn. A function is asked then, for an
 * element the redraw made.
 */
export function refocus(...candidates: (HTMLElement | string | (() => HTMLElement | null | undefined) | null | undefined)[]): void {
  requestAnimationFrame(() => {
    // A button just disabled can still be the active element in this frame.
    const at = document.activeElement;
    if (at && at !== document.body && !at.matches(":disabled")) return;
    for (const c of candidates) {
      const el = typeof c === "string" ? document.querySelector<HTMLElement>(c) : typeof c === "function" ? c() : c;
      if (!el?.isConnected || el === document.body || el.matches(":disabled")) continue;
      return el.focus();
    }
  });
}

/**
 * Once el has gone from the page, as when the reply to an action redraws the
 * view without it, gives the focus it dropped to the first of candidates that
 * can take it. Gives up after five seconds if el stays.
 */
export function refocusWhenGone(el: Element, ...candidates: Parameters<typeof refocus>): void {
  const stop = performance.now() + 5000;
  const look = () => {
    if (!el.isConnected) return refocus(...candidates);
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  look();
}

let before: HTMLElement | null = null;

/** Shows or hides the terminal dock, moving focus into the terminal when it opens and out of it when it closes. */
export async function toggleDockWithFocus(app: Controller): Promise<void> {
  const { dockOpen, dockView } = app.state;
  const opening = !dockOpen || dockView !== "terminal";
  const active = document.activeElement as HTMLElement | null;
  const inDock = !!active?.closest(".dock");
  if (opening && active && !inDock) before = active;
  await app.toggleDock();
  if (opening) return void focusTerminal();
  // Hidden: the element that was focused is gone from the page when it was in the dock.
  if (inDock || !document.activeElement || document.activeElement === document.body) {
    restoreTarget(before, editorFocus())?.focus();
  }
}

/** The terminal's input exists a moment after the dock opens: wait for it, for up to a second. */
function focusTerminal(): void {
  const stop = performance.now() + 1000;
  const look = () => {
    const input = document.querySelector<HTMLElement>(".dock textarea.xterm-helper-textarea");
    if (input) return input.focus();
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  look();
}

/** The editor's focus: the active tab of the focused group, or an editor in it. */
const editorFocus = () => document.querySelector<HTMLElement>("main.groups [role=tab][aria-selected=true], main.groups [contenteditable=true]");

let beforeTool: HTMLElement | null = null;

/** The tool windows a shortcut shows, as the stripe names them. */
export type ToolKey = "files" | "sessions" | "changes" | "team" | "structure";

/**
 * A tool window's shortcut, as JetBrains IDEs have it: it shows the window and
 * moves the focus into it, and pressed again while the focus is in the
 * window, hides it and puts the focus back where it was, or on the editor.
 */
export function toolShortcut(app: Controller, tool: ToolKey): void {
  const active = document.activeElement as HTMLElement | null;
  const inTool = !!active?.closest("aside.tool");
  const now = app.state.tool;
  const shown = now === tool || (tool === "changes" && now === "review");
  if (shown && inTool) {
    app.store.set({ tool: undefined });
    requestAnimationFrame(() => restoreTarget(beforeTool, editorFocus())?.focus());
    return;
  }
  if (active && active !== document.body && !inTool) beforeTool = active;
  if (tool === "team") app.showTeam();
  else if (!shown) app.showTool(tool, false);
  focusSoon("aside.tool", ".tool-body");
}

/**
 * Worktrees' shortcut. Worktrees is a tab, not a tool window, so pressed again
 * from inside it puts the focus back where it was and leaves the tab open.
 */
export function worktreesShortcut(app: Controller): void {
  const active = document.activeElement as HTMLElement | null;
  if (active?.closest(".worktrees")) {
    restoreTarget(beforeTool, editorFocus())?.focus();
    return;
  }
  if (active && active !== document.body) beforeTool = active;
  app.open({ kind: "trees" });
  focusSoon(".worktrees", ".worktrees");
}

/**
 * Focuses a view once it is drawn, which can take a moment for one loaded on
 * first use: its list's Tab stop, or else the first control in its body, or
 * else in the view. Waits for up to a second.
 */
function focusSoon(view: string, bodyOf: string): void {
  const stop = performance.now() + 1000;
  const look = () => {
    const tool = document.querySelector<HTMLElement>(view);
    const body = tool?.matches(bodyOf) ? tool : tool?.querySelector<HTMLElement>(bodyOf);
    const inBody = body?.querySelector<HTMLElement>('[tabindex="0"]') ?? [...(body?.querySelectorAll<HTMLElement>(focusable) ?? [])].find((el) => !el.matches('[tabindex="-1"]'));
    if (inBody) return inBody.focus();
    if (performance.now() < stop) return void requestAnimationFrame(look);
    // Nothing in the body to focus, such as an empty list: a control of the window will do.
    [...(tool?.querySelectorAll<HTMLElement>(focusable) ?? [])].find((el) => !el.matches('[tabindex="-1"]') && !el.closest(".split"))?.focus();
  };
  look();
}
