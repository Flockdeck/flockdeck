// The sections of the settings tab. A section is one entry here, and its page
// loads the first time it opens. Notifications and Devices are also in the
// status bar, so their code is there from the start.
import type { ComponentType } from "preact";
import { lazy } from "../app/lazy.tsx";
import { DevicesPage } from "../devices/Devices.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";

// settings: what each page sets, as Search finds it.
export const pages: { id: string; label: string; page: ComponentType; settings: string[] }[] = [
  {
    id: "general",
    label: "General",
    page: lazy(() => import("./General.tsx").then((m) => m.General)),
    settings: ["Start Flockdeck when you sign in", "Check this computer", "Theme", "Accent colour", "Reset layout", "Keymap", "Keyboard shortcuts", "Fold markers", "Sticky lines", "Inlay hints", "Format on save", "Terminal font", "Terminal font size", "Scrollback", "Terminal cursor", "Screen reader mode", "Local history", "TODO words", "Debugging", "js-debug"],
  },
  { id: "templates", label: "Live templates", page: lazy(() => import("../templates/TemplatesSettings.tsx").then((m) => m.TemplatesSettings)), settings: ["Live templates", "Snippets"] },
  { id: "claude", label: "Claude and API keys", page: lazy(() => import("./claude/ClaudeSettings.tsx").then((m) => m.ClaudeSettings)), settings: ["Claude sign-in", "Update Claude Code", "API keys", "Ask before a session starts a helper", "Model"] },
  { id: "notifications", label: "Notifications", page: NotificationSettings, settings: ["Notice when a session is waiting", "Notice when a session finishes", "Browser notifications", "System notifications"] },
  { id: "remote", label: "Remote and account", page: lazy(() => import("./Remote.tsx").then((m) => m.Remote)), settings: ["Remote access", "Relay", "Pair a device", "Account", "Desktops on the account", "Delete account"] },
  { id: "devices", label: "Devices", page: DevicesPage, settings: ["Devices", "Device roles", "Allow pairing by email"] },
  { id: "audit", label: "Audit log", page: lazy(() => import("./AuditLog.tsx").then((m) => m.AuditLog)), settings: ["Audit log"] },
  { id: "updates", label: "Updates", page: lazy(() => import("./Updates.tsx").then((m) => m.Updates)), settings: ["Check for updates", "Install a version", "Restart Flockdeck", "Detach", "Quit Flockdeck"] },
  { id: "help", label: "Help and logs", page: lazy(() => import("./Help.tsx").then((m) => m.Help)), settings: ["Help", "Host log"] },
];
