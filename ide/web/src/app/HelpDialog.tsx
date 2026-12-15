// The keyboard shortcuts dialog, F1. Its lists load the first time it opens.
import { Fragment } from "preact";
import { bindingOf, changedOn, comboLabel, editorKeyList, editorKeyOf, shortcutList, type Bindings } from "../settings/model.ts";
import { Button, Dialog } from "../controls/index.ts";
import { diffKeys } from "../review/keys.ts";
import { debugSteps } from "../debug/debug.ts";
import { isMac, useApp, useAppPick } from "./ctx.ts";
import { goToLineKey } from "./shortcuts.ts";
import { inDesktopWindow } from "../devices/model.ts";
import { terminalKeys } from "../term/zoom.ts";

/** Every key the window answers, from the tables that bind them. desktop: the installed app's window, which has keys a browser keeps. */
export const shortcuts = (changed: Bindings, mac: boolean, desktop: boolean): [string, string][] => [
  ["F1", "Keyboard shortcuts"],
  ["Shift twice", "Files, sessions and actions"],
  ...shortcutList.map((x): [string, string] => [comboLabel(bindingOf(x.id, changed, mac), mac), x.label]),
  ...(desktop ? ([[comboLabel(goToLineKey(mac), mac), "Go to line"]] as [string, string][]) : []),
  [mac ? "Cmd+Enter" : "Ctrl+Enter", "Commit from the message field, start from New session, merge from Confirm merge, or save a review comment"],
  ["Shift+Space", "Pick every line from the last one picked to this one, on a line's sign in a diff"],
  ["Shift+F10 / Menu key", "The focused item's menu, as a right click opens"],
  ["Left / Right", "Move along a tab strip; Enter shows the tab"],
  ["Delete", "Close the focused tab, or remove the focused bookmark, breakpoint or watch from its list"],
  ["F2", "Set a variable's value, while the debugger is paused"],
  ["Alt+click", "Add a caret, in the editor"],
  ["Alt+Shift+drag", "Select a column, in the editor"],
  ...editorKeyList.map((k): [string, string] => [comboLabel(editorKeyOf(k, mac), mac), `${k.label}, in the editor`]),
  ["Escape, then Tab", "Move on from the editor, where Tab indents"],
  ["F6 / Shift+F6", "Next or previous part of the window"],
  ...terminalKeys(mac),
  [mac ? "Cmd+wheel" : "Ctrl+wheel", "Bigger or smaller text, in a terminal"],
  ...diffKeys(mac),
  ...debugSteps.map((s): [string, string] => [s.key, `${s.text}, while the debugger is paused`]),
];

export function HelpDialog({ close }: { close: () => void }) {
  const app = useApp();
  const { settings } = useAppPick("settings");
  return (
    <Dialog title="Keyboard shortcuts" onCancel={close} actions={<Button onClick={close}>Close</Button>}>
      <Button variant="link" onClick={() => (close(), void app.signIn())}>
        Sign in to Claude
      </Button>
      <Button variant="link" onClick={() => (close(), app.openSettings("help"))}>
        Help and logs
      </Button>
      <dl class="facts">
        {shortcuts(changedOn(settings), isMac(), inDesktopWindow()).map(([k, v]) => (
          <Fragment key={k + v}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </Fragment>
        ))}
      </dl>
    </Dialog>
  );
}
