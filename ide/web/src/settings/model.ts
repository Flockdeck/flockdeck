// Settings as plain values: the defaults the window draws with before the host
// has answered, and the shortcuts with what may replace them.
import type { Desktop, RemoteState, Session, Settings, UpdateStatus } from "../../../proto/ts/proto.ts";
import { plural, sentence, versionName } from "../app/text.ts";
import type { Transport } from "../net/transport.ts";

export const defaults: Settings = {
  accent: "#5b83ff",
  shortcuts: {},
  updateCheck: true,
  terminal: { fontSize: 12.5, scrollback: 10000, cursor: "block", cursorBlink: true, screenReader: false },
};

export const accents = [
  { value: "#5b83ff", name: "Blue" },
  { value: "#b18cff", name: "Violet" },
  { value: "#56c2a8", name: "Teal" },
];

export type Shortcut =
  | "commandBox" | "files" | "sessions" | "changes" | "worktrees" | "team"
  | "dock" | "waitingNext" | "waitingPrev" | "save" | "replace";

export type Bindings = Partial<Record<Shortcut, string>>;

/** terminal: the action also works while a terminal has the focus. */
export const shortcutList: { id: Shortcut; label: string; keys: string; terminal: boolean }[] = [
  { id: "commandBox", label: "Search", keys: "Mod+KeyP", terminal: false },
  { id: "files", label: "Files", keys: "Alt+Digit1", terminal: true },
  { id: "sessions", label: "Sessions", keys: "Alt+Digit2", terminal: true },
  { id: "changes", label: "Changes", keys: "Alt+Digit3", terminal: true },
  { id: "worktrees", label: "Worktrees", keys: "Alt+Digit4", terminal: true },
  { id: "team", label: "Team", keys: "Alt+Digit5", terminal: true },
  { id: "dock", label: "Show or hide terminal", keys: "Alt+Digit0", terminal: true },
  { id: "waitingNext", label: "Next session that needs you", keys: "Alt+KeyJ", terminal: true },
  { id: "waitingPrev", label: "Previous session that needs you", keys: "Alt+KeyK", terminal: true },
  { id: "save", label: "Save", keys: "Mod+KeyS", terminal: false },
  { id: "replace", label: "Replace in files", keys: "Mod+Shift+KeyH", terminal: false },
];

export const bindingOf = (id: Shortcut, changed: Bindings): string =>
  changed[id] ?? shortcutList.find((s) => s.id === id)!.keys;

interface Pressed {
  code: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

/**
 * The combo a key press is, by its code so that macOS Option does not turn a
 * letter into a symbol. Undefined for a press that cannot be a shortcut.
 */
export function comboOf(e: Pressed, mac: boolean): string | undefined {
  if (!/^(Key[A-Z]|Digit\d|F([1-9]|1[0-2]))$/.test(e.code)) return undefined;
  const mod = mac ? e.metaKey : e.ctrlKey;
  const other = mac ? e.ctrlKey : e.metaKey;
  if (other || mod === e.altKey) return undefined;
  return (mod ? "Mod+" : "Alt+") + (e.shiftKey ? "Shift+" : "") + e.code;
}

export function comboLabel(combo: string, mac: boolean): string {
  const parts = combo.split("+").map((p) => (p === "Mod" ? (mac ? "Cmd" : "Ctrl") : p.replace(/^(Key|Digit)/, "")));
  // Ctrl and Cmd read with a space, as the toolbar writes them.
  return parts.join(parts[0] === "Alt" || parts.length > 2 ? "+" : " ");
}

const browser = /^Mod\+(Shift\+)?(Key[WTNQRLFDJ]|Digit\d)$|^Mod\+KeyH$|^Mod\+Shift\+Key[ICOBP]$|^Mod\+Key[CVXZYAGO]$|^Alt\+F4$|^(Mod|Alt)\+(Shift\+)?F(5|11|12)$/;
// What readline, shells and the CLI use.
const shell = /^Alt\+(Shift\+)?Key[BFD]$/;

/**
 * Why this combo cannot be that action's, if it cannot. With the changed
 * bindings, also when the action that has it could not take this one's in a swap.
 */
export function refused(id: Shortcut, combo: string, changed?: Bindings): string | undefined {
  if (browser.test(combo)) return "The browser uses that one.";
  if (shell.test(combo)) return "Terminals use that one.";
  const action = shortcutList.find((s) => s.id === id)!;
  if (action.terminal && !combo.startsWith("Alt+")) return "This one works from a terminal, so it needs Alt.";
  if (combo === "Mod+KeyS" && id !== "save") return "Save uses that one.";
  const other = changed && clash(id, combo, changed);
  if (other && refused(other.id, bindingOf(id, changed))) return `${other.label} uses that one, and cannot take ${action.label}'s keys in a swap.`;
  return undefined;
}

/** The other action this combo already belongs to. */
export const clash = (id: Shortcut, combo: string, changed: Bindings) =>
  shortcutList.find((s) => s.id !== id && bindingOf(s.id, changed) === combo);

/**
 * The changed bindings after giving an action a combo. An action that had it
 * takes the one this action had.
 */
export function rebind(changed: Bindings, id: Shortcut, combo: string): Record<string, string> {
  const next: Record<string, string> = { ...(changed as Record<string, string>) };
  const other = clash(id, combo, changed);
  const had = bindingOf(id, changed);
  next[id] = combo;
  if (other) next[other.id] = had;
  for (const s of shortcutList) if (next[s.id] === s.keys) delete next[s.id];
  return next;
}

/** The rows of the account section. */
export function accountRows(s: RemoteState): [string, string][] {
  const a = s.account;
  if (!a) return [];
  return [
    ["Account", a.email || "No email address"],
    ["Plan", a.plan || (a.subscribed ? "Subscribed" : "No plan")],
    ["Linked", plural(a.desktops, "computer")],
  ];
}

const sessions = (n: number) => (n === 1 ? "1 session is" : `${n} sessions are`);

export function versionLine(s: UpdateStatus): string {
  const current = versionName(s.current);
  if (s.staged && s.staged !== s.current) return `${current}, ${versionName(s.staged)} installs at the next restart`;
  if (s.available && s.latest) return `${current}, ${versionName(s.latest)} available`;
  if (!s.checkedAt) return current;
  return s.latest ? `${current}, latest` : `${current}, no releases yet`;
}

/** What a restart would stop, counted from the live session list. */
type Busy = { open: number; working: number; waiting: number };

export function busyCounts(list: readonly Pick<Session, "state">[]): Busy {
  const count = (...states: Session["state"][]) => list.filter((s) => states.includes(s.state)).length;
  return { open: list.length - count("exited"), working: count("working", "starting"), waiting: count("waiting") };
}

/** The restart dialog's title. It names Flockdeck, so it does not read as restarting the computer. */
export const restartTitle = (machine: string, version?: string) =>
  version ? `Update Flockdeck on ${machine} to ${versionName(version)} and restart?` : `Restart Flockdeck on ${machine}?`;

export function restartText(b: Busy): string {
  if (b.open === 0) return "No session is open.";
  const after = "All conversations can be resumed afterwards.";
  const busy = b.working + b.waiting;
  if (busy === 0) return `No session is busy. ${after}`;
  const parts = [];
  if (b.working > 0) parts.push(`${sessions(b.working)} working`);
  if (b.waiting > 0) parts.push(b.working > 0 ? `${b.waiting} ${b.waiting === 1 ? "is" : "are"} waiting on you` : `${sessions(b.waiting)} waiting on you`);
  return `${parts.join(" and ")}. ${busy === 1 ? "Its current turn" : "Their current turns"} will be lost. ${after}`;
}

export const quitText = (open: number): string =>
  open === 0 ? "No session is running." : `${sessions(open)} running. Their current turns are lost. Conversations can be resumed.`;

/** Shown while the account in use is the one the previous version of the app had. */
export const importedNotice = "The account from the previous version was kept. Devices paired with it must pair again.";

/** Said once, when the host has carried projects over from the previous version of the app. */
export const importedProjectsText = (n: number): string =>
  `${n === 1 ? "1 project was" : `${n} projects were`} brought over from the previous version. Nothing in the old app's folder was changed.`;

/** Said on a machine that had the previous version of the app, until dismissed. */
export const cutoverNotice =
  "This version has no msg, inbox, task or baton commands. The previous version still has them; set FLOCKDECK_UPDATE=off there to keep it from updating.";

/** A new tab, as far as Billing uses one. */
export interface BillingTab {
  opener: unknown;
  location: { replace(url: string): void };
  close(): void;
}

/** What Billing needs of the browser the page is in. */
export interface BillingBrowser {
  /** A blank tab, or null where none can be opened. */
  tab(): BillingTab | null;
}

/** Said when the relay has no billing link to give. */
export const billingElsewhere = "This relay has no billing to open.";

/**
 * The Billing button. The host asks the relay for a link that signs this
 * account in to its subscribe or billing page, a new one each time.
 *
 * At the host's own computer the host opens it in the system browser, since
 * the desktop window cannot, and the page never has the link. Elsewhere the
 * tab is opened before asking, while the click still counts, or a browser
 * blocks it as a pop-up; its opener is cut before it goes anywhere.
 *
 * The answer is what to tell the user, if anything.
 */
export async function openBilling(host: Pick<Transport, "call">, local: boolean, browser: BillingBrowser): Promise<string | undefined> {
  const tab = local ? null : browser.tab();
  if (!local && !tab) throw new Error("No new tab could be opened. Allow pop-ups for this page, then try again.");
  if (tab) tab.opener = null;
  try {
    const link = await host.call("remote.billingLink", { open: local });
    if (!tab) return "Billing opened in your browser.";
    tab.location.replace(link.url!);
    return undefined;
  } catch (e) {
    tab?.close();
    if ((e as { code?: string }).code === "not_found") return billingElsewhere;
    throw e;
  }
}

/**
 * The "Join code for another computer". The host asks the relay for a code
 * once this computer is on an account. A code from another computer is
 * entered here only while remote access is off on this machine: turning it on
 * is when the host registers, and a host that has registered does not use one.
 */
export function joinCode(s: RemoteState): { reason?: string; enter: boolean } {
  const enter = s.local && !s.enabled;
  if (!s.enabled) return { reason: "Turn remote access on first", enter };
  if (!s.account) return { reason: s.accountError ? "The relay did not answer" : "Not registered with the relay yet", enter };
  return { enter };
}

/** The command that puts another computer on the account with code. */
export const joinCommand = (code: string) => `FLOCKDECK_REMOTE_JOIN=${code} flockdeck remote enable`;

/** A desktop's state, as its row shows it. */
export function desktopState(d: Desktop): string {
  if (d.online) return "Online";
  return d.lastSeen ? `Last seen ${new Date(d.lastSeen).toLocaleString()}` : "Not seen yet";
}

/** Whether e is the answer of a host too old to have the method, such as 1.0.3. */
export const olderHost = (e: unknown) => (e as { code?: string }).code === "invalid" && (e as Error).message === "unknown method";

/** Said in place of what a host that is too old cannot do. */
export const olderHostText = (where: string) => `Update Flockdeck on ${where} to see and remove the desktops on this account, and to make join codes here.`;

export const updateFailedText = (error: string) => `${sentence(error)} Nothing was changed.`;
