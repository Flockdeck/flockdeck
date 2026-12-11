// The sections of the settings tab. A section is one entry here, and its page
// loads the first time it opens. Notifications and Devices are also in the
// status bar, so their code is there from the start.
import type { ComponentType } from "preact";
import { lazy } from "../app/lazy.tsx";
import { DevicesPage } from "../devices/Devices.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";

export const pages: { id: string; label: string; page: ComponentType }[] = [
  { id: "general", label: "Appearance, keys, terminal", page: lazy(() => import("./General.tsx").then((m) => m.General)) },
  { id: "templates", label: "Live templates", page: lazy(() => import("../templates/TemplatesSettings.tsx").then((m) => m.TemplatesSettings)) },
  { id: "claude", label: "Claude and API keys", page: lazy(() => import("./claude/ClaudeSettings.tsx").then((m) => m.ClaudeSettings)) },
  { id: "notifications", label: "Notifications", page: NotificationSettings },
  { id: "remote", label: "Remote and account", page: lazy(() => import("./Remote.tsx").then((m) => m.Remote)) },
  { id: "devices", label: "Devices", page: DevicesPage },
  { id: "audit", label: "Audit log", page: lazy(() => import("./AuditLog.tsx").then((m) => m.AuditLog)) },
  { id: "updates", label: "Updates", page: lazy(() => import("./Updates.tsx").then((m) => m.Updates)) },
  { id: "help", label: "Help and logs", page: lazy(() => import("./Help.tsx").then((m) => m.Help)) },
];
