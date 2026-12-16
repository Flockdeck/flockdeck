// The notices of state files the host moved aside, each with what was lost
// and where the old file is kept, until dismissed. StateNotices.tsx loads
// them when there is one.
import { useContext } from "preact/hooks";
import { Banner } from "../controls/Banner.tsx";
import { Button } from "../controls/Button.tsx";
import { focusNearWhenGone } from "../controls/opener.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import type { Controller } from "./controller.ts";
import { useApp, useAppPick } from "./ctx.ts";
import { visible } from "./text.ts";

/** Puts a state notice away for good: no window shows it again. */
async function dismiss(app: Controller, path: string): Promise<void> {
  await app.attempt(async () => {
    await app.transport.call("state.dismiss", { path });
    app.store.set((s) => ({ stateNotices: s.stateNotices.filter((n) => n.path !== path) }));
  });
}

/** Shows a file the host moved aside in this computer's file manager. */
const reveal = (app: Controller, path: string) => app.attempt(() => app.transport.call("state.reveal", { path }));

export function StateNoticeList() {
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
              <Button small onClick={() => void reveal(app, n.path)}>
                Show in folder
              </Button>
            )}
            <Button small onClick={() => (focusNearWhenGone(document.activeElement?.closest(".banner")), void dismiss(app, n.path))}>
              Dismiss
            </Button>
          </div>
        </Banner>
      ))}
    </>
  );
}
