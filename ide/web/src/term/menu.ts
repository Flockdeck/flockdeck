// The terminal's context menu.
import { copyOrSay, pasteOrSay, type MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { isMac } from "../app/ctx.ts";
import type { Held } from "./held.ts";
import { pastable } from "./paste.ts";

/** What the terminal menu needs of the app and of the terminal. */
type TerminalMenuApp = Pick<Controller, "readOnly" | "say">;
type TerminalMenuTerm = { term: Pick<Held["term"], "getSelection" | "paste" | "selectAll" | "clear" | "focus"> } & Partial<Pick<Held, "zoomed" | "resetZoom">>;

/** Copy, paste, select all, find and clear for a terminal. find opens Find in terminal on it. */
export function terminalItems(app: TerminalMenuApp, t: TerminalMenuTerm, find?: () => void): MenuItem[] {
  const text = t.term.getSelection();
  const say = (s: string) => app.say(s);
  return [
    { label: "Copy", disabled: !text, run: () => void copyOrSay(text, say) },
    {
      label: "Paste",
      disabled: app.readOnly,
      run: () =>
        pasteOrSay((data) => {
          t.term.paste(pastable(data));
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
    ...(find ? [{ label: "Find in terminal", hint: isMac() ? "Cmd+F" : "Ctrl+Shift+F", run: find }] : []),
    { label: "Clear", hint: "this window only", run: () => t.term.clear() },
    // Ctrl and the wheel changed the text size in this window.
    ...(t.zoomed?.() ? [{ label: "Reset text size", run: () => t.resetZoom?.() }] : []),
  ];
}
