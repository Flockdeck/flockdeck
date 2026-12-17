// Settings as plain values: the shortcuts (keys.ts) with what may replace
// them, the accounts, updates and billing, and the defaults (defaults.ts).
import type { Desktop, RelayAccount, RemoteState, Session, UpdateStatus } from "../../../proto/ts/proto.ts";
import { plural, sentence, versionName, visible } from "../app/text.ts";
import type { Transport } from "../net/transport.ts";
import { defaults, onMac } from "./defaults.ts";
import { bindingOf, clash, defaultOf, shortcutList, type Bindings, type Shortcut } from "./keys.ts";

export { defaults, onMac };
export * from "./keys.ts";

export const accents = [
  { value: "#5b83ff", name: "Blue" },
  { value: "#b18cff", name: "Violet" },
  { value: "#56c2a8", name: "Teal" },
];

/** The settings patch that makes changed this platform's shortcuts. */
export const shortcutsPatch = (changed: Record<string, string>, mac = onMac()) => (mac ? { macShortcuts: changed } : { shortcuts: changed });

/**
 * The changed bindings after giving an action a combo. An action that had it
 * takes the one this action had.
 */
export function rebind(changed: Bindings, id: Shortcut, combo: string, mac = onMac()): Record<string, string> {
  const next: Record<string, string> = { ...(changed as Record<string, string>) };
  const other = clash(id, combo, changed, mac);
  const had = bindingOf(id, changed, mac);
  next[id] = combo;
  if (other) next[other.id] = had;
  for (const s of shortcutList) if (next[s.id] === defaultOf(s.id, mac)) delete next[s.id];
  return next;
}

/** The rows of the account section. */
export function accountRows(s: RemoteState): [string, string][] {
  const a = s.account;
  if (!a) return [];
  return [
    ["Account", a.email || "No email address"],
    ["Plan", a.plan || (a.subscribed ? "Subscribed" : "No plan")],
  ];
}

/** What the person types to delete the account. The host checks it too. */
export const confirmDelete = "delete";

/** Why the account cannot be deleted from here, if it cannot. Only a desktop
 * on the account may delete it, so a lost or stolen device cannot. */
export function deleteReason(a: RelayAccount, local: boolean): string | undefined {
  if (!local) return "Delete the account from a desktop on the account";
  if (a.subscribed) return "Cancel the subscription from Billing first";
  return undefined;
}

/** What deleting the relay account removes, for its confirmation. */
export function deleteAccountText(a: RelayAccount, machine: string): string[] {
  const whose = a.email ? `The relay account for ${visible(a.email)}` : "The relay account";
  return [
    `${whose} is deleted, with its ${plural(a.desktops, "desktop")}, ${machine} included.`,
    "Remote access turns off on each of them, and no device can reach them through the relay until they join an account again. Paired devices are kept.",
    "This cannot be undone.",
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

export const restartText = (b: Busy): string => busyText(b, "Open sessions start again once Flockdeck is back.");

/** The quit dialog's words: the files with unsaved edits, what is lost, and that the sessions come back. */
export const quitText = (b: Busy, unsaved = 0): string =>
  (unsaved ? `${plural(unsaved, "file has", "files have")} unsaved edits, which cannot be saved once Flockdeck quits. Cancel to save them first. ` : "") +
  busyText(b, "The sessions running now start again the next time Flockdeck starts.");

function busyText(b: Busy, after: string): string {
  if (b.open === 0) return "No session is open.";
  const busy = b.working + b.waiting;
  if (busy === 0) return `No session is busy. ${after}`;
  const parts = [];
  if (b.working > 0) parts.push(`${sessions(b.working)} working`);
  if (b.waiting > 0) parts.push(b.working > 0 ? `${b.waiting} ${b.waiting === 1 ? "is" : "are"} waiting on you` : `${sessions(b.waiting)} waiting on you`);
  return `${parts.join(" and ")}. ${busy === 1 ? "Its current turn" : "Their current turns"} will be lost. ${after}`;
}

/** A new tab, as far as Billing uses one. */
interface BillingTab {
  opener: unknown;
  location: { replace(url: string): void };
  close(): void;
}

/** What Billing needs of the browser the page is in. */
interface BillingBrowser {
  /** A blank tab, or null where none can be opened. */
  tab(): BillingTab | null;
}

/**
 * Billing's tabs, opened by win. The tab is opened without noopener, since
 * that gives back no tab to send on. The remote client's
 * Cross-Origin-Opener-Policy is same-origin-allow-popups so that this tab
 * still reaches the billing service.
 */
export const billingTabs = (win: { open(url: string, target: string): BillingTab | null }): BillingBrowser => ({ tab: () => win.open("", "_blank") });

/** Said when the relay has no billing link to give. */
export const billingElsewhere = "Billing is not available on this Flockdeck Remote service.";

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
 * A code is made only at a computer on the account, not from a device.
 */
export function joinCode(s: RemoteState): { reason?: string; enter: boolean } {
  const enter = s.local && !s.enabled;
  if (!s.enabled) return { reason: "Turn remote access on first", enter };
  if (!s.account) return { reason: s.accountError ? "The relay did not answer" : "Not registered with the relay yet", enter };
  if (!s.local) return { reason: "Make a join code on a desktop on the account", enter };
  return { enter };
}

/** The command that puts another desktop on the account with code. */
export const joinCommand = (code: string) => `FLOCKDECK_REMOTE_JOIN=${code} flockdeck remote enable`;

/** A desktop's state, as its row shows it. */
export function desktopState(d: Desktop): string {
  if (d.online) return "Online";
  return d.lastSeen ? `Last seen ${new Date(d.lastSeen).toLocaleString()}` : "Not seen yet";
}


export const updateFailedText = (error: string) =>
  `${sentence(error)} Nothing was changed, and this version keeps running. Try again later. If it fails again, the Flockdeck log, under Settings, Help and logs, says why.`;

/** What a restart put off until no session works says: when it comes, and what goes in with it. */
export const waitingText = (staged: string | undefined) =>
  `Flockdeck restarts${staged ? ` into ${versionName(staged)}` : ""} as soon as no session is working. Sessions waiting on you do not hold it up.`;
