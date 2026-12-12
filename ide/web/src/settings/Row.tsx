// One setting: its name and help on the left, its control on the right.
import type { ComponentChildren } from "preact";

/** What a setting kept by the window, on a page of the host's settings, says of itself. */
export const deviceNote = "Kept on this device, so each device has its own.";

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
