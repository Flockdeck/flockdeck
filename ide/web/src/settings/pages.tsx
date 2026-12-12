// The sections of the settings tab. A section is one entry here, and its page
// loads the first time it opens. Notifications is also in the status bar, so
// its code is there from the start.
import type { ComponentType } from "preact";
import { lazy } from "../app/lazy.tsx";
import { NotificationSettings } from "../notify/Notifications.tsx";

/**
 * keptBy says who a page's settings belong to: the host, which only an
 * Owner device changes and every device shares; the open project, on the
 * host; or this device. allProjects: the page's settings are the host's for
 * every project, as the page says above them. settings is what the page
 * shows, in its own words, as Search finds it; aliases are other words for
 * some of them, which Search finds too.
 */
export const pages: {
  id: string;
  label: string;
  page: ComponentType;
  keptBy: "host" | "project" | "device";
  allProjects?: boolean;
  settings: string[];
  aliases?: Record<string, string[]>;
}[] = [
  {
    id: "general",
    label: "General",
    page: lazy(() => import("./General.tsx").then((m) => m.General)),
    keptBy: "host",
    allProjects: true,
    settings: [
      "Appearance", "Accent", "Editor", "Fold markers beside the line numbers", "Sticky lines", "Inlay hints", "Terminal", "Font size", "Cursor", "Scrollback",
      "Screen reader mode", "Keyboard shortcuts", "Layout", "Reset layout", "Startup", "Start Flockdeck when you sign in",
      "Sessions", "Ask before starting a session when memory is low",
      "Local history", "Keep versions for", "Space for versions", "TODO words", "Debugging", "js-debug path",
    ],
    aliases: {
      Accent: ["theme", "colour", "color"],
      "Font size": ["text size", "zoom"],
      "Keyboard shortcuts": ["keybindings", "keymap", "hotkeys", "keys"],
      "Start Flockdeck when you sign in": ["autostart", "login", "launch at startup"],
      "Screen reader mode": ["accessibility"],
      "Ask before starting a session when memory is low": ["RAM", "out of memory"],
      "Local history": ["backup", "earlier versions"],
      "js-debug path": ["debugger", "node debugging"],
    },
  },
  {
    id: "project",
    label: "This project",
    page: lazy(() => import("./ProjectSettings.tsx").then((m) => m.ProjectSettings)),
    keptBy: "project",
    settings: ["Model for new sessions", "Ask before a session starts a helper", "Reformat files with the language server when they are saved", "Run the latest tests again when a file is saved"],
    aliases: {
      "Reformat files with the language server when they are saved": ["format on save", "formatter"],
      "Run the latest tests again when a file is saved": ["rerun on save", "watch tests"],
      "Ask before a session starts a helper": ["spawn", "team"],
    },
  },
  {
    id: "templates",
    label: "Live templates",
    page: lazy(() => import("../templates/TemplatesSettings.tsx").then((m) => m.TemplatesSettings)),
    keptBy: "host",
    allProjects: true,
    settings: ["Live templates", "The editor's own"],
    aliases: { "Live templates": ["snippets", "abbreviations"] },
  },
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
    aliases: { "Push to devices": ["phone", "mobile"], "System notification": ["alerts"] },
  },
  {
    id: "remote",
    label: "Remote and account",
    page: lazy(() => import("./Remote.tsx").then((m) => m.Remote)),
    keptBy: "host",
    settings: ["Remote access", "Join code from another desktop", "Invite", "Account", "Plan", "Billing", "Desktops", "Join code for another desktop", "Delete account", "Relay"],
  },
  { id: "devices", label: "Devices", page: lazy(() => import("../devices/Devices.tsx").then((m) => m.DevicesPage)), keptBy: "host", settings: ["Devices", "Pair a device", "Make Owner", "Make Watch", "Revoke", "Allow pairing by email"] },
  { id: "audit", label: "Audit log", page: lazy(() => import("./AuditLog.tsx").then((m) => m.AuditLog)), keptBy: "host", settings: ["Audit log"] },
  {
    id: "updates",
    label: "Updates",
    page: lazy(() => import("./Updates.tsx").then((m) => m.Updates)),
    keptBy: "host",
    settings: ["Version", "Check for updates", "Check once a day", "Install a version", "Restart Flockdeck", "Detach", "Quit Flockdeck"],
    aliases: { "Check for updates": ["upgrade"], "Install a version": ["downgrade", "roll back"] },
  },
  {
    id: "help",
    label: "Help and logs",
    page: lazy(() => import("./Help.tsx").then((m) => m.Help)),
    keptBy: "host",
    settings: ["Help", "What's new", "Host log", "Check this computer", "Install Flockdeck on another machine"],
  },
];
