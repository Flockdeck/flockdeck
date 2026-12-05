// The sections of the settings tab. A section is one entry here.
import type { ComponentType } from "preact";
import { DeviceTable } from "../devices/Devices.tsx";
import "../devices/devices.css";
import { Audit } from "./Audit.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";
import { ClaudeSettings } from "./claude/ClaudeSettings.tsx";
import { General } from "./General.tsx";
import { Help } from "./Help.tsx";
import { Remote } from "./Remote.tsx";
import { Updates } from "./Updates.tsx";

export const pages: { id: string; label: string; page: ComponentType }[] = [
  { id: "general", label: "Appearance, keys, terminal", page: General },
  { id: "claude", label: "Claude and API keys", page: ClaudeSettings },
  { id: "notifications", label: "Notifications", page: NotificationSettings },
  { id: "remote", label: "Remote and account", page: Remote },
  { id: "devices", label: "Devices", page: () => <DeviceTable /> },
  { id: "audit", label: "Audit log", page: Audit },
  { id: "updates", label: "Updates", page: Updates },
  { id: "help", label: "Help and logs", page: Help },
];
