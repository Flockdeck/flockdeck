// The sections of the settings tab. A section is one entry here, and its page
// loads the first time it opens. Notifications and Devices are also in the
// status bar, so their code is there from the start.
import type { ComponentType } from "preact";
import { lazy } from "../app/lazy.tsx";
import { DevicesPage } from "../devices/Devices.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";

/**
 * keptBy says who a page's settings belong to: the host, which only an
 * Owner device changes and every device shares, or this device. settings is
 * what the page shows, in its own words, as Search finds it.
 */
export const pages: { id: string; label: string; page: ComponentType; keptBy: "host" | "device"; settings: string[] }[] = [
  {
    id: "general",
    label: "General",
    page: lazy(() => import("./General.tsx").then((m) => m.General)),
    keptBy: "host",
    settings: [
      "Appearance", "Accent", "Editor", "Fold markers beside the line numbers", "Sticky lines", "Inlay hints", "Terminal", "Font size", "Cursor", "Scrollback",
      "Screen reader mode", "Keyboard shortcuts", "Layout", "Reset layout", "Startup", "Start Flockdeck when you sign in",
      "Local history", "Keep versions for", "Space for versions", "TODO words", "Debugging", "js-debug path",
    ],
  },
  {
    id: "project",
    label: "This project",
    page: lazy(() => import("./ProjectSettings.tsx").then((m) => m.ProjectSettings)),
    keptBy: "host",
    settings: ["Model for new sessions", "Ask before a session starts a helper", "Reformat files with the language server when they are saved", "Run the latest tests again when a file is saved"],
  },
  { id: "templates", label: "Live templates", page: lazy(() => import("../templates/TemplatesSettings.tsx").then((m) => m.TemplatesSettings)), keptBy: "host", settings: ["Live templates", "The editor's own"] },
  {
    id: "claude",
    label: "Claude and API keys",
    page: lazy(() => import("./claude/ClaudeSettings.tsx").then((m) => m.ClaudeSettings)),
    keptBy: "host",
    settings: ["Sign-in", "Claude Code", "Install Claude Code", "Update Claude Code", "API keys"],
  },
  {
    id: "notifications",
    label: "Notifications",
    page: NotificationSettings,
    keptBy: "device",
    settings: ["Notice in this window when a session is waiting", "Also when a session finishes its turn", "When a helper finishes", "Browser notification", "System notification", "Push to devices", "Push to this device"],
  },
  {
    id: "remote",
    label: "Remote and account",
    page: lazy(() => import("./Remote.tsx").then((m) => m.Remote)),
    keptBy: "host",
    settings: ["Remote access", "Join code from another desktop", "Invite", "Account", "Plan", "Billing", "Desktops", "Join code for another desktop", "Delete account", "Relay"],
  },
  { id: "devices", label: "Devices", page: DevicesPage, keptBy: "host", settings: ["Devices", "Pair a device", "Make Owner", "Make Watch", "Revoke", "Allow pairing by email"] },
  { id: "audit", label: "Audit log", page: lazy(() => import("./AuditLog.tsx").then((m) => m.AuditLog)), keptBy: "host", settings: ["Audit log"] },
  {
    id: "updates",
    label: "Updates",
    page: lazy(() => import("./Updates.tsx").then((m) => m.Updates)),
    keptBy: "host",
    settings: ["Version", "Check for updates", "Check once a day", "Install a version", "Restart Flockdeck", "Detach", "Quit Flockdeck"],
  },
  {
    id: "help",
    label: "Help and logs",
    page: lazy(() => import("./Help.tsx").then((m) => m.Help)),
    keptBy: "host",
    settings: ["Help", "What's new", "Host log", "Check this computer", "Install Flockdeck on another machine"],
  },
];
