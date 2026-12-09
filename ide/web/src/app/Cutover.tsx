import { Banner, Button } from "../controls/index.ts";
import { cutoverNotice } from "../settings/model.ts";
import { useApp, useAppState } from "./ctx.ts";

/** What a person who updated from the previous app is told, once. */
export function Cutover() {
  const app = useApp();
  const { cutover } = useAppState();
  // Only an owner can dismiss it, so only an owner is shown it.
  if (!cutover || app.watchOnly) return null;
  return (
    <Banner tone="info" title="Updated from the previous version">
      <span class="grow">{cutoverNotice}</span>
      <Button small onClick={() => void app.dismissCutover()}>
        Dismiss
      </Button>
    </Banner>
  );
}
