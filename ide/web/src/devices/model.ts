// The device list's rules, apart from how it is drawn.
import type { Device, DeviceNotice } from "../../../proto/ts/proto.ts";
import { cleanName } from "../net/remote/name.ts";
import { type Storage, readStrings } from "../app/storage.ts";
import type { Trouble } from "../net/remote/connect.ts";
import { lapsedText, limitText, refusedLongText, refusedText, relayText, versionText } from "./trouble.ts";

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

/** What a Watch device can do, and what it cannot until it is an Owner. */
export const watchCan = "see sessions but not answer Claude, type or change settings";

/** What verifying a device lets it do, said before Verify: Make Owner comes next. */
export const verifyText = `It will ${watchCan}. You can make it an Owner next.`;

/** What raising a device paired by email is called, and why only the computer can. */
export const compareThenOwner = "Compare codes, then make Owner";
export const ownerAtComputer = "A device paired by email is made an Owner at the machine";
export const confirmAtComputer = "A device paired by email is confirmed at the machine";
/** How a device paired by email is marked until its safety code is compared at the computer. */
export const addedByEmail = "added by email";
/** What revoking a device paired by email leaves open while the setting is on. */
export const pairsAgainByEmail = "It can pair again by email as Watch while email pairing is on. Turn it off to stop that.";

/** Why a device cannot turn on a setting only the host's own computer turns on: pairing by email, starting at sign-in. */
export const turnOnAtComputer = "Turn this on at the machine";

export { inDesktopWindow } from "../app/inwindow.ts";

export { ownerOnly } from "./owneronly.ts";

// The connection texts are trouble.ts's, kept apart for the phone's first load;
// the desk's lost-connection dialog's is here.
export * from "./trouble.ts";

/**
 * What the lost-connection dialog says while it retries (ide/docs/channel.md section 4.8). quit is
 * set when this window quit the host, whose sessions start again with the next host.
 */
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
          : // The window cannot tell a dropped link from a restart, as for an update, which ends the sessions and starts them again.
            "Your sessions keep running there. If Flockdeck restarted, they start again with it.";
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
