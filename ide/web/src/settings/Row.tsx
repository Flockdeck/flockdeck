// One setting: its name and help on the left, its control on the right.
import type { ComponentChildren } from "preact";

/** What a setting kept by the window, on a page of the host's settings, says of itself. */
export const deviceNote = "Kept on this device, so each device has its own.";

/** What screen reader mode does, and that each device has its own. Terminal settings and the phone's More both show it. */
export const screenReaderHint = `Terminals give a screen reader their text as lines it can read. ${deviceNote}`;

export function Row(p: { label: string; help?: ComponentChildren; children?: ComponentChildren }) {
  return (
    <div class="setting-row">
      <span class="setting-name">
        <b>{p.label}</b>
        {p.help && <span class="muted">{p.help}</span>}
      </span>
      <span class="setting-control">{p.children}</span>
    </div>
  );
}
