// The status bar's Devices button and the notices about devices beside it.
// The list opens in a dialog whose code loads the first time it opens.
import { useState } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { lazy } from "../app/lazy.tsx";
import { Announce, Button } from "../controls/index.ts";
import { focusNearWhenGone } from "../controls/opener.ts";
import type { Device } from "../../../proto/ts/proto.ts";
import { dismiss, noticeText, unseen } from "./model.ts";

const Devices = lazy(() => import("./Devices.tsx").then((m) => m.Devices));

/** The notices of ide/docs/channel.md section 6.5, and the way to the list. */
export function DevicesButton() {
  const app = useApp();
  // The list opens on its own, or on revoking the device a notice names.
  const [open, setOpen] = useState<{ revoke?: Device }>();
  // A host without remote has no list, so a failed read shows nothing.
  const read = useLoad(
    () => app.transport.call("devices.list", {}).then((r) => ({ all: unseen(r.notices ?? [], app.storage), devices: r.devices ?? [] })),
    [],
    { follow: (again) => [app.transport.on("device.changed", again)] },
  );
  const notices = read.value ?? { all: [], devices: [] };
  const first = notices.all[0];
  // A device added by email is removed from its notice, while it is listed.
  const added = first?.kind === "email" ? notices.devices.find((d) => d.id === first.deviceId) : undefined;
  return (
    <>
      {/* There before a notice, so that one arriving is read out. */}
      <Announce text={first ? noticeText(first, notices.devices) : ""} />
      {first && (
        <span class="status-item is-waiting">
          {noticeText(first, notices.devices)}{" "}
          {added && (
            <Button variant="link" onClick={() => setOpen({ revoke: added })}>
              Remove...
            </Button>
          )}{" "}
          <Button
            variant="link"
            onClick={() => {
              focusNearWhenGone(document.activeElement?.closest(".devices-notice"));
              dismiss(first.id, app.storage);
              read.set({ ...notices, all: notices.all.slice(1) });
            }}
          >
            Dismiss
          </Button>
        </span>
      )}
      <button type="button" class="status-item" onClick={() => setOpen({})}>
        Devices
      </button>
      {open && <Devices asked={open.revoke && { kind: "revoke", device: open.revoke }} onClose={() => setOpen(undefined)} />}
    </>
  );
}
