// The device list's rules, apart from how it is drawn.
import type { Device, DeviceNotice } from "../../../proto/ts/proto.ts";
import { cleanName } from "../net/remote/text.ts";
import type { Trouble } from "../net/remote/connect.ts";
import { type Storage, readStrings } from "../app/storage.ts";
import { clock, day } from "../app/time.ts";

/** How long a pairing link has left, as m:ss, or undefined once it has expired. */
export function timeLeft(expiresAt: string, now: number): string | undefined {
  const s = Math.ceil((Date.parse(expiresAt) - now) / 1000);
  if (!(s > 0)) return undefined;
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/** Names were chosen by whoever paired, so they are cleaned before showing. */
export const deviceName = (d: Pick<Device, "name">): string => cleanName(d.name, "unnamed device");

export function who(id: string, devices: readonly Device[]): string {
  if (id === "shell") return "the shell";
  if (id === "email") return "email";
  const d = devices.find((x) => x.id === id);
  return d ? deviceName(d) : "a removed device";
}

/** What revoking the target takes with it: all it added or verified, however far. */
export function cascade(devices: readonly Device[], target: string): Device[] {
  const gone = new Set([target]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const d of devices) {
      if (!gone.has(d.id) && (gone.has(d.addedBy) || gone.has(d.verifiedBy ?? ""))) {
        gone.add(d.id);
        grew = true;
      }
    }
  }
  return devices.filter((d) => d.id !== target && gone.has(d.id));
}

/**
 * Whether this page is in the desktop window, which marks the address it
 * opens (desk.AppURL in the host).
 */
/** What the email pairing setting says, on (true) or off. channel.md 5.7. */
export const emailPairingText = (on: boolean, machine: string): string =>
  on
    ? `A device can pair with ${machine} by a link emailed to the account's address. It joins as Watch. To confirm one, compare the safety code it shows with the one listed here.`
    : `Devices pair with ${machine} by the link from Pair a device or flockdeck remote pair.`;

/** What raising a device paired by email is called, and why only the computer can. */
export const compareThenOwner = "Compare codes, then make Owner";
export const ownerAtComputer = "A device paired by email is made an Owner at the computer";
export const confirmAtComputer = "A device paired by email is confirmed at the computer";
/** How a device paired by email is marked until its safety code is compared at the computer. */
export const addedByEmail = "added by email";

/** Why a device cannot turn on a setting only the host's own computer turns on: pairing by email, starting at sign-in. */
export const turnOnAtComputer = "Turn this on at the computer";

export function inDesktopWindow(search = globalThis.location?.search ?? ""): boolean {
  return new URLSearchParams(search).get("window") === "app";
}

/**
 * What the lost-connection dialog says while it retries (ide/docs/channel.md section 4.8). quit is
 * set when this window quit the host, whose sessions start again with the next host.
 */
/** Either side may be the older one: a page reload fixes the page, an update the machine. */
export const versionText = (machine: string) =>
  `This page and ${machine} run different versions of Flockdeck. Reload the page. If that does not help, update Flockdeck on ${machine}.`;

/**
 * What a Watch device is told of anything only an Owner can do, everywhere:
 * as a disabled control's reason, in place of a screen it cannot use, and for
 * a refusal from the host. Actions are hidden instead where hiding loses
 * nothing; a control that also shows state is disabled with this reason.
 */
export const ownerOnly = "Only an Owner device can do this";

/** How a device that can only watch comes to act. */
export const raiseText = (machine: string) =>
  `To act from this device, make it an Owner: on ${machine} or an Owner device, open Settings > Devices and choose Make Owner.`;

/**
 * What a device the machine turns away is told, however long it lasts. A relay
 * that has just restarted turns devices away too, until their hosts send their
 * routes again, as does a desktop until it signs in again, so nothing is said
 * of revoking.
 */
export const refusedText = (machine: string) => `${machine} isn't available right now.`;

/**
 * What else to do once the machine has turned this device away for a while:
 * a desktop signed out or with remote access off is turned on there, and a
 * device removed there is paired again. Neither is said as fact, since a
 * relay can turn a device away too.
 */
export const refusedLongText = (machine: string) =>
  `If ${machine} was signed out of Flockdeck Remote or remote access was turned off, turn it on there. If this device was removed from ${machine}, forget ${machine} here and pair again.`;

/** The relay did not answer: this device may be offline, and the machine is not to blame. */
export const relayText = "Could not reach Flockdeck Remote. Check that this device is online.";

/** Whether the machine has turned this device away for long enough that Forget is offered beside Retry. */
export const forgetHelps = (trouble: Trouble): boolean => trouble === "refused_long";

/** The relay turned the connection away at one of its limits (channel.md 8.6). */
export const limitText = "Too many connections right now.";

/** The relay turned the connection away because the machine's Flockdeck
 * Remote account has no trial or subscription left (close 4003). */
export const lapsedText =
  "Flockdeck Remote's trial or subscription has ended for this account. Subscribe in Flockdeck on your desktop, under Settings > Remote and account.";

export function lostText(machine: string, trouble: Trouble, attempt: number | undefined, quit = false, inWindow = false): string {
  if (trouble === "version") return versionText(machine);
  const why = quit
    ? inWindow
      ? // The window starts the host when it opens, and leaves a host quit on purpose stopped until then.
        "Flockdeck was quit. To use it again, close this window and open Flockdeck. Its sessions start again with it."
      : `Flockdeck was quit on ${machine}. To use it again, run flockdeck serve on ${machine} and open the address it prints. Its sessions start again with it.`
    : trouble === "relay"
      ? relayText
      : trouble === "refused"
      ? refusedText(machine)
      : trouble === "refused_long"
      ? `${refusedText(machine)} ${refusedLongText(machine)}`
      : trouble === "limit"
        ? limitText
        : trouble === "lapsed"
          ? lapsedText
          : "Your sessions are still running there.";
  return `${why} Reconnecting${attempt === undefined ? "" : `, attempt ${attempt}`}.`;
}

const dismissed = "flockdeck.notices.dismissed";

/** Each client shows a notice until its own user dismisses it (ide/docs/channel.md section 6.5). */
export function unseen(notices: readonly DeviceNotice[], storage: Storage): DeviceNotice[] {
  const seen = new Set(readStrings(storage, dismissed));
  return notices.filter((n) => !seen.has(n.id));
}

export function dismiss(id: string, storage: Storage): void {
  storage.setItem(dismissed, JSON.stringify([...readStrings(storage, dismissed), id].slice(-500)));
}

export function noticeText(n: DeviceNotice, devices: readonly Device[]): string {
  const name = cleanName(n.device, "unnamed device");
  const by = who(n.by, devices);
  if (n.kind === "pending") return `${name} paired and is waiting to be verified.`;
  if (n.kind === "verified") return `${name} was verified by ${by}.`;
  if (n.kind === "email") return `${name} was added by email.`;
  return `${name} was given a higher role by ${by}.`;
}

/**
 * What a grant dialog allows. The passkey cannot be started until the codes are
 * ticked, and nothing is granted without both (channel.md 6.4).
 */
export function grantReady(g: { needsCode: boolean; hasCode: boolean; ticked: boolean; needsPasskey: boolean; hasProof: boolean }) {
  const compared = !g.needsCode || (g.hasCode && g.ticked);
  const proved = !g.needsPasskey || g.hasProof;
  const why = !compared && !proved ? "Tick the box and use your passkey first" : !compared ? "Tick the box first" : !proved ? "Use your passkey first" : undefined;
  return { passkey: compared, grant: compared && proved, whyNotGrant: why };
}

/** "Last seen 14:05", with the day when it was not today: a phone may have been away a week. */
const lastSeenLine = (seen: Date | undefined, now = new Date()) =>
  (seen ? `Last seen ${seen.toDateString() === now.toDateString() ? clock(seen) : `${day(seen)}, ${clock(seen)}`}. ` : "") +
  "Check that it is on, awake and online. Still trying.";

/**
 * Whether Retry can help: not while the account has lapsed, which only a
 * subscription ends, nor for a page of another version, which needs Reload.
 * The connection is tried again in the background either way.
 */
export const retryHelps = (trouble: Trouble): boolean => trouble !== "lapsed" && trouble !== "version";

/** The title and line of the unreachable screen. A machine that turns this
 * device away answers, so its line does not say to check that it is on. */
export function unreachableText(machine: string, seen: Date | undefined, trouble: Trouble, now = new Date()): [string, string] {
  if (trouble === "refused") return [`Cannot reach ${machine}`, `${refusedText(machine)} Still trying.`];
  if (trouble === "refused_long") return [`Cannot reach ${machine}`, `${refusedText(machine)} ${refusedLongText(machine)} Still trying.`];
  if (trouble === "relay") return ["Cannot reach Flockdeck Remote", "Check that this device is online. It connects by itself once it is. Still trying."];
  if (trouble === "version") return ["Update this page to continue", versionText(machine)];
  if (trouble === "limit") return [`Cannot reach ${machine}`, `${limitText} Trying again.`];
  if (trouble === "lapsed") return [`Cannot reach ${machine}`, `${lapsedText} This page connects by itself once you have.`];
  return [`Cannot reach ${machine}`, lastSeenLine(seen, now)];
}
