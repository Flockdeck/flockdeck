// The state files the host could not read and moved aside: one notice each,
// saying what was lost and where the old file is kept, until dismissed.
import { useContext } from "preact/hooks";
import { Banner, Button } from "../controls/index.ts";
import { focusNearWhenGone } from "../controls/opener.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { useApp, useAppPick } from "./ctx.ts";
import { visible } from "./text.ts";

export function StateNotices() {
  const app = useApp();
  const { stateNotices } = useAppPick("stateNotices");
  // The folder opens in the file manager of the computer the host runs on.
  const remote = useContext(RemoteContext);
  return (
    <>
      {stateNotices.map((n) => (
        <Banner key={n.path} tone="warning" title={n.message}>
          <span class="grow">
            The old file is kept at <code>{visible(n.path)}</code>.
          </span>
          <div class="actions">
            {!remote && (
              <Button small onClick={() => void app.revealStateNotice(n.path)}>
                Show in folder
              </Button>
            )}
            <Button small onClick={() => (focusNearWhenGone(document.activeElement?.closest(".banner")), void app.dismissStateNotice(n.path))}>
              Dismiss
            </Button>
          </div>
        </Banner>
      ))}
    </>
  );
}
