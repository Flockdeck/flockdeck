// The sections of the settings tab. A section is one entry here, and its page
// loads the first time it opens. Notifications is also in the status bar, so
// its code is there from the start.
import type { ComponentType } from "preact";
import { lazy } from "../app/lazy.tsx";
import { NotificationSettings } from "../app/views.ts";
import { shortcutList } from "./model.ts";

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
  /** Some of the page's rows are kept by each device, and say so. */
  someOnDevice?: boolean;
  settings: string[];
  aliases?: Record<string, string[]>;
}[] = [
  {
    id: "general",
    label: "General",
    page: lazy(() => import("./General.tsx").then((m) => m.General)),
    keptBy: "host",
    allProjects: true,
    someOnDevice: true,
    settings: [
      "Appearance", "Accent", "Layout", "Reset layout", "Startup", "Start Flockdeck when you sign in",
      "Sessions", "Ask before starting a session when memory is low", "Local history", "Keep versions for", "Space for versions",
    ],
    aliases: {
      Accent: ["theme", "colour", "color"],
      Layout: ["panes", "panels", "dock", "sidebar"],
      "Keep versions for": ["retention", "how long"],
      "Space for versions": ["storage", "disk space"],
      "Start Flockdeck when you sign in": ["autostart", "start at login", "launch at startup"],
      "Ask before starting a session when memory is low": ["RAM", "out of memory"],
      "Local history": ["backup", "earlier versions"],
    },
  },
  {
    id: "editor",
    label: "Editor",
    page: lazy(() => import("./General.tsx").then((m) => m.EditorSettings)),
    keptBy: "host",
    allProjects: true,
    settings: ["Fold markers beside the line numbers", "Sticky lines", "Inlay hints", "TODO words", "Debugging", "js-debug path"],
    aliases: {
      "js-debug path": ["debugger", "node debugging"],
      "Fold markers beside the line numbers": ["folding", "gutter", "collapse"],
      "Sticky lines": ["sticky scroll", "scope", "function name at the top"],
      "Inlay hints": ["parameter names", "type hints", "LSP"],
      "TODO words": ["FIXME", "HACK", "comments"],
    },
  },
  {
    id: "terminal",
    label: "Terminal",
    page: lazy(() => import("./General.tsx").then((m) => m.TerminalPage)),
    keptBy: "host",
    allProjects: true,
    someOnDevice: true,
    settings: ["Font size", "Cursor", "Scrollback", "Screen reader mode"],
    aliases: {
      "Font size": ["text size", "zoom"],
      Cursor: ["caret", "blink"],
      Scrollback: ["history", "lines kept", "buffer"],
      "Screen reader mode": ["accessibility", "NVDA", "VoiceOver", "JAWS"],
    },
  },
  {
    id: "keys",
    label: "Keys",
    page: lazy(() => import("./General.tsx").then((m) => m.KeysSettings)),
    keptBy: "host",
    allProjects: true,
    // Each action is found by its name, which takes Search to its row.
    settings: ["Keyboard shortcuts", ...shortcutList.map((s) => s.label)],
    aliases: { "Keyboard shortcuts": ["keybindings", "keymap", "hotkeys", "keys"] },
  },
  {
    id: "project",
    label: "This project",
    page: lazy(() => import("./ProjectSettings.tsx").then((m) => m.ProjectSettings)),
    keptBy: "project",
    settings: ["Provider for new sessions", "Model for new sessions", "Ask before a session starts a helper", "Reformat files with the language server when they are saved", "Run the latest tests again when a file is saved"],
    aliases: {
      "Reformat files with the language server when they are saved": ["format on save", "formatter", "LSP", "prettier", "gofmt"],
      "Run the latest tests again when a file is saved": ["rerun on save", "watch tests"],
      "Ask before a session starts a helper": ["spawn", "team", "helpers", "subagents"],
      "Model for new sessions": ["default model", "opus", "sonnet", "haiku"],
      "Provider for new sessions": ["default provider"],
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
    aliases: { "Sign-in": ["sign in", "log in", "login", "sign out", "log out", "logout", "switch account", "Claude account", "subscription"], "API keys": ["token", "secret", "ANTHROPIC_API_KEY"] },
  },
  {
    id: "providers",
    label: "Providers",
    page: lazy(() => import("../providers/ProviderSettings.tsx").then((m) => m.ProviderSettings)),
    keptBy: "host",
    allProjects: true,
    settings: ["Providers", "Add provider", "Local (Ollama)", "Local (mlx-asm)", "Anthropic-compatible service", "Test"],
    aliases: { Providers: ["local model", "Ollama", "base URL", "offline model", "self-hosted"] },
  },
  {
    id: "notifications",
    label: "Notifications",
    page: NotificationSettings,
    keptBy: "device",
    settings: ["Notice in this window when a session is waiting", "Also when a session finishes its turn", "When a helper finishes", "Browser notification", "System notification", "Show session names in notifications", "Push to devices", "Push to this device"],
    aliases: { "Push to devices": ["phone", "mobile"], "System notification": ["alerts", "sound", "do not disturb"] },
  },
  {
    id: "remote",
    label: "Remote and account",
    page: lazy(() => import("./Remote.tsx").then((m) => m.Remote)),
    keptBy: "host",
    settings: ["Remote access", "Join code from another desktop", "Invite", "Account", "Plan", "Billing", "Desktops", "Add another desktop", "Delete account", "Relay"],
    aliases: { "Remote access": ["phone", "reach from anywhere", "away from the computer"], Billing: ["subscription", "invoice", "payment"], "Add another desktop": ["join code"] },
  },
  { id: "devices", label: "Devices", page: lazy(() => import("../devices/Devices.tsx").then((m) => m.DevicesPage)), keptBy: "host", settings: ["Devices", "Pair a device", "Make Owner", "Make Watch", "Revoke", "Allow pairing by email"], aliases: { "Pair a device": ["add phone", "QR code"], "Make Owner": ["permissions", "full access"], "Make Watch": ["read only", "view only"], Revoke: ["remove device", "lost phone"] } },
  { id: "audit", label: "Audit log", page: lazy(() => import("./AuditLog.tsx").then((m) => m.AuditLog)), keptBy: "host", settings: ["Audit log"], aliases: { "Audit log": ["security", "who did what"] } },
  {
    id: "updates",
    label: "Updates",
    page: lazy(() => import("./Updates.tsx").then((m) => m.Updates)),
    keptBy: "host",
    settings: ["Version", "Check for updates", "Check once a day", "Install a version", "Restart Flockdeck", "Detach", "Quit Flockdeck"],
    aliases: { "Check for updates": ["upgrade", "new version"], "Check once a day": ["automatic updates"], "Install a version": ["downgrade", "roll back"], "Quit Flockdeck": ["stop", "exit", "shut down"] },
  },
  {
    id: "help",
    label: "Help and logs",
    page: lazy(() => import("./Help.tsx").then((m) => m.Help)),
    keptBy: "host",
    settings: ["Help", "What's new", "Flockdeck log", "Check this machine", "Install Flockdeck on another machine"],
    aliases: { "Flockdeck log": ["logs", "errors", "diagnostics", "host log"], "What's new": ["release notes", "changelog"], "Check this machine": ["doctor", "troubleshoot", "computer"] },
  },
];
