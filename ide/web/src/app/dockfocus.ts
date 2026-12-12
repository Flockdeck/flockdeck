// Where focus goes when the terminal or another pane is shown or hidden from
// the keyboard: into it, wherever it lives, and back out to where it was.
import type { Controller } from "./controller.ts";
import { focusable, usable } from "../controls/opener.ts";
import type { PaneId } from "../dock/model.ts";

/** The selector of the place a pane shows in. */
export const paneSel = (p: PaneId) => `[data-pane="${p}"]`;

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
 * to, as the search box does when it closes. From the second frame, as the
 * search box puts the focus back in the first, for up to a second, as the
 * dock's code loads on first use.
 */
export function focusResultsSoon(): void {
  const stop = performance.now() + 1000;
  const look = () => {
    const tab = document.querySelector<HTMLElement>(`${paneSel("results")} [role="tablist"] [role="tab"][aria-selected="true"]`);
    if (tab) return tab.focus();
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  requestAnimationFrame(() => requestAnimationFrame(look));
}

let before: HTMLElement | null = null;

/** Shows or hides the terminal dock, moving focus into the terminal when it opens and out of it when it closes. */
export async function toggleDockWithFocus(app: Controller): Promise<void> {
  const opening = !app.paneShown("terminal");
  const active = document.activeElement as HTMLElement | null;
  const inDock = !!active?.closest(paneSel("terminal"));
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
    const input = document.querySelector<HTMLElement>(`${paneSel("terminal")} textarea.xterm-helper-textarea`);
    if (input) return input.focus();
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  look();
}

/** The editor's focus: the active tab of the focused group, or an editor in it. */
const editorFocus = () => document.querySelector<HTMLElement>("main.groups [role=tab][aria-selected=true], main.groups [contenteditable=true]");

/** Into the editor: the text of the focused group's file, else its tab. */
export function focusEditor(): void {
  const group = document.querySelector("main.groups .group.is-focused") ?? document.querySelector("main.groups .group");
  const target = group?.querySelector<HTMLElement>(".group-body [contenteditable=true]") ?? group?.querySelector<HTMLElement>("[role=tab][aria-selected=true]");
  target?.focus();
}

// The regions F6 moves between, in the order the page has them.
const regions = "header.toolbar, .stripe-bar, .dock-area, main.groups, .pane-float, footer.statusbar, .toast";
// Where the focus was in each region, to go back to.
const lastIn = new WeakMap<Element, HTMLElement>();

/** Moves the focus to the next region, or with step -1 the one before, as F6 and Shift+F6 do. */
export function cycleRegion(step: 1 | -1): void {
  const all = [...document.querySelectorAll(regions)].filter((r) => !r.parentElement?.closest(regions));
  if (!all.length) return;
  const active = document.activeElement as HTMLElement | null;
  const here = all.findIndex((r) => r.contains(active));
  if (here >= 0 && active) lastIn.set(all[here]!, active);
  const next = all[(here < 0 ? (step > 0 ? 0 : all.length - 1) : here + step + all.length) % all.length]!;
  const kept = lastIn.get(next);
  if (kept?.isConnected && next.contains(kept)) return kept.focus();
  if (next.matches("main.groups")) return focusEditor();
  [...next.querySelectorAll<HTMLElement>(focusable)].find(usable)?.focus();
}

/**
 * Whether Esc at this element goes back to the editor, as in JetBrains IDEs:
 * from a pane outside the editor, unless a field or a menu takes the Esc.
 */
export function escapesToEditor(target: Element): boolean {
  if (!target.closest("[data-pane]") || target.closest("main.groups")) return false;
  if (target.closest("input, textarea, select, [contenteditable=true], .term, [role=menu], [role=dialog]")) return false;
  return !document.querySelector("[role=menu], [role=dialog]");
}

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
  // Changes' shortcut also reaches Review, which took its place.
  const pane: PaneId = tool === "changes" && app.paneShown("review") && !app.paneShown("changes") ? "review" : tool;
  const inTool = !!active?.closest(paneSel(pane));
  const shown = app.paneShown(pane);
  if (shown && inTool) {
    app.hidePane(pane);
    requestAnimationFrame(() => restoreTarget(beforeTool, editorFocus())?.focus());
    return;
  }
  if (active && active !== document.body && !inTool) beforeTool = active;
  if (tool === "team") app.showTeam();
  else if (!shown) app.showPane(pane);
  focusPane(pane);
}

/** Puts the focus in a pane once it is drawn, wherever it lives. */
export function focusPane(p: PaneId): void {
  focusSoon(paneSel(p), ".tool-body");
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
    const inBody = body?.querySelector<HTMLElement>('[tabindex="0"]') ?? [...(body?.querySelectorAll<HTMLElement>(focusable) ?? [])].find((el) => !el.matches('[tabindex="-1"]') && usable(el));
    if (inBody) return inBody.focus();
    if (performance.now() < stop) return void requestAnimationFrame(look);
    // Nothing in the body to focus, such as an empty list: a control of the window will do.
    [...(tool?.querySelectorAll<HTMLElement>(focusable) ?? [])].find((el) => !el.matches('[tabindex="-1"]') && !el.closest(".split") && usable(el))?.focus();
  };
  look();
}
