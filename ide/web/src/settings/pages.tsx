// The sections of the settings tab. A section is one entry here.
import type { ComponentType } from "preact";
import { useState } from "preact/hooks";
import { Button } from "../controls/index.ts";
import { Devices } from "../devices/Devices.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";
import { General } from "./General.tsx";
import { Help } from "./Help.tsx";

function DevicesPage() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <p class="muted">Paired devices, their roles and the audit log.</p>
      <Button onClick={() => setOpen(true)}>Open devices</Button>
      {open && <Devices onClose={() => setOpen(false)} />}
    </>
  );
}

export const pages: { id: string; label: string; page: ComponentType }[] = [
  { id: "general", label: "Appearance, keys, terminal", page: General },
  { id: "notifications", label: "Notifications", page: NotificationSettings },
  { id: "devices", label: "Devices", page: DevicesPage },
  { id: "help", label: "Help and logs", page: Help },
];
