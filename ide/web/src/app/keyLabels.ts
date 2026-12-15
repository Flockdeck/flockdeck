// The keys of the window's actions as written on screen, for the desktop
// window's views. Apart from ctx.ts, so that the phone does not load the
// shortcut tables.
import { bindingOf, changedOn, comboLabel, type Shortcut } from "../settings/model.ts";
import { isMac, useAppPick } from "./ctx.ts";

/** The keys an action has now, as written on screen. */
export function useKeys() {
  const { settings } = useAppPick("settings");
  return (id: Shortcut) => comboLabel(bindingOf(id, changedOn(settings)), isMac());
}
