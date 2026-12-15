// The permission mode a new session starts in: the user's own setting, said
// in a line, and every other mode one step away under More modes.
import { useState } from "preact/hooks";
import { Button, Select } from "../controls/index.ts";
import { modeHint, permissionModes } from "./model.ts";

export function ModeField(p: { mode: string; onMode: (mode: string) => void }) {
  // A mode already chosen keeps the list open, so what is set stays in view.
  const [more, setMore] = useState(p.mode !== "");
  if (!more) {
    return (
      <div class="field mode-field">
        <span class="field-label">Permission mode</span>
        <span>{permissionModes[0]!.label}</span>
        <span class="muted hint">{modeHint("")}</span>
        <Button small variant="link" onClick={() => setMore(true)}>
          More modes
        </Button>
      </div>
    );
  }
  return <Select label="Permission mode" value={p.mode} options={permissionModes} onInput={p.onMode} hint={modeHint(p.mode)} />;
}
