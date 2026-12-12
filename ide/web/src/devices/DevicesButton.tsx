// The status bar's Devices button and the notices about devices beside it.
// The list opens in a dialog whose code loads the first time it opens.
import { useState } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { lazy } from "../app/lazy.tsx";
import { Button } from "../controls/index.ts";
import { dismiss, noticeText, unseen } from "./model.ts";

const Devices = lazy(() => import("./Devices.tsx").then((m) => m.Devices));

/** The notices of ide/docs/channel.md section 6.5, and the way to the list. */
export function DevicesButton() {
  const app = useApp();
  const [open, setOpen] = useState(false);
  // A host without remote has no list, so a failed read shows nothing.
  const read = useLoad(
    () => app.transport.call("devices.list", {}).then((r) => ({ all: unseen(r.notices ?? [], app.storage), devices: r.devices ?? [] })),
    [],
    { follow: (again) => [app.transport.on("device.changed", again)] },
  );
  const notices = read.value ?? { all: [], devices: [] };
  const first = notices.all[0];
  return (
    <>
      {first && (
        <span class="status-item is-waiting" role="status">
          {noticeText(first, notices.devices)}{" "}
          <Button
            variant="link"
            onClick={() => {
              dismiss(first.id, app.storage);
              read.set({ ...notices, all: notices.all.slice(1) });
            }}
          >
            Dismiss
          </Button>
        </span>
      )}
      <button type="button" class="status-item" onClick={() => setOpen(true)}>
        Devices
      </button>
      {open && <Devices onClose={() => setOpen(false)} />}
    </>
  );
}
