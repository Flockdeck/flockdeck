// Pairing by an emailed link (ide/docs/channel.md section 5.7). The device asks
// the relay for a link bound to a secret it keeps; the link, opened here, names
// the desktops that allow it, and each one is paired over flockdeck-pair/1 with
// a new identity whose fingerprint the relay passes on.
import { carry, troubleOf, type Remote } from "../net/remote/connect.ts";
import { RelayError } from "../net/remote/relay.ts";
import type { Channel } from "../net/remote/secure.ts";
import { cleanName } from "../net/remote/name.ts";
import { toBase64url } from "../net/remote/text.ts";
import { hostId, StorageUnavailable, UnsupportedBrowser, type Machine } from "../net/remote/vault.ts";
import { relayTroubleText } from "./pairing.ts";

/** What the page says once a link has been asked for. */
export const linkSentText = "If that address belongs to a Flockdeck Remote account, a link is on its way. Open it on this device within 10 minutes.";

/** What an emailed link that opens nothing says. */
export const emailLinkGone = "This link no longer works. Ask for a new one on this device.";

const offline = relayTroubleText("relay", "try again")!;

/** What a refused request or link says, from the relay's close code. */
export function emailRelayText(e: unknown): string {
  if (e instanceof UnsupportedBrowser || e instanceof StorageUnavailable) return e.message;
  if (e instanceof RelayError) {
    if (e.code === 4004) return emailLinkGone;
    // The relay refuses an address it will not mail with a policy close.
    if (e.code === 1008) return "Flockdeck cannot use that email address. Check it and try again.";
    if (e.code === 4010) return "Pairing by email is not available. Scan the code that Pair a device shows on your desktop instead.";
    // It could not look the address up.
    if (e.code === 1011) return "Flockdeck Remote could not do that. Try again in a few minutes.";
    return relayTroubleText(troubleOf(e), "try again") ?? offline;
  }
  return offline;
}

/**
 * Asks the relay to mail a link for this device to email. The answer is the
 * same whether the address has an account or not.
 */
export async function askForLink(remote: Remote, email: string): Promise<void> {
  // The secret kept already, if any: a new one would stop every link still in
  // flight, which the relay bound to it, from opening here.
  const bind = (await remote.vault.bind()) ?? crypto.getRandomValues(new Uint8Array(32));
  // Kept first: the link may be opened in another tab before this one hears back.
  await remote.vault.keepBind(bind);
  const reply = await remote.ask({ request: { email: email.trim(), bind: toBase64url(bind) } });
  if (reply.type !== "sent") throw new Error("unexpected reply");
}

export type DesktopState =
  | { step: "pairing" }
  /** sameName: a machine this device already has is called the same, with another identity (channel.md 5.5). */
  | { step: "done"; id: string; code: string[]; sameName: boolean }
  /** This device has a pin for it already, which the desktop still lists. */
  | { step: "known"; id: string }
  /** reason "full": the desktop has the most devices it can pair. */
  | { step: "failed"; reason?: "full" };

export interface Desktop {
  name: string;
  state: DesktopState;
}

export type EmailState = { step: "opening" } | { step: "failed"; reason: string } | { step: "desktops"; desktops: Desktop[] };

export interface EmailPairing {
  readonly state: EmailState;
  watch(listener: (s: EmailState) => void): () => void;
  stop(): void;
}

const encode = (v: unknown) => new TextEncoder().encode(JSON.stringify(v));
const decode = (b: Uint8Array): Record<string, unknown> => {
  const v: unknown = JSON.parse(new TextDecoder().decode(b));
  return v && typeof v === "object" ? (v as Record<string, unknown>) : {};
};
const text = (v: unknown): string => {
  if (typeof v !== "string" || v === "") throw new Error("unexpected reply");
  return v;
};

/** The safety code of a machine this device is paired with, as both ends show it. */
export async function machineCode(remote: Remote, m: Machine): Promise<string[]> {
  const mine = remote.secure.publicKeys(await remote.vault.open(m.seed), m.edPublic);
  return remote.secure.safetyCode(m.host, mine);
}

/** What a machine paired by email and not yet confirmed says, in the list and after pairing. */
export const unconfirmedText =
  "Not confirmed. Check that the desktop lists this device with the same safety code in Settings > Devices, then confirm it here.";

/** Opens the emailed link code and pairs with every desktop it names. */
export function openEmailLink(remote: Remote, code: string, deviceName: string): EmailPairing {
  const listeners = new Set<(s: EmailState) => void>();
  const channels = new Set<Channel>();
  let state: EmailState = { step: "opening" };
  let stopped = false;
  let halt = () => {};
  // Rejects once the person leaves, so nothing waits on the relay after that.
  const halted = new Promise<never>((_, reject) => (halt = () => reject(new Error("stopped"))));
  halted.catch(() => {});
  const set = (next: EmailState) => {
    if (stopped) return;
    state = next;
    listeners.forEach((l) => l(next));
  };
  const name = cleanName(deviceName, "unnamed device");

  const pairOne = async (session: string, host: string): Promise<DesktopState> => {
    const identity = await remote.vault.newIdentity(remote.secure, name);
    const seed = await remote.vault.open(identity.seed);
    const mine = remote.secure.publicKeys(seed, identity.edPublic);
    const tunnel = await Promise.race([remote.tunnels("email-pair/connect", { session, host, fingerprint: toBase64url(mine.fingerprint) }), halted]);
    if (stopped) {
      tunnel.close();
      return { step: "failed" };
    }
    const channel = await carry(
      tunnel,
      remote.secure.dialEmailPair({
        seed,
        ed25519Public: identity.edPublic,
        sign: remote.vault.sign(identity),
        send: (b) => tunnel.send(b),
        close: () => tunnel.close(),
      }),
    );
    channels.add(channel);
    try {
      const id = hostId(channel.host.fingerprint);
      const pinned = await remote.vault.machine(id);
      if (stopped) return { step: "failed" };
      // Closed before the request, so the desktop adds nothing, unless it
      // says it no longer lists the key pinned: then the pin is dead, and
      // this pairing replaces it.
      if (pinned && (await stillListed(channel, pinned))) return { step: "known", id };
      if (stopped) return { step: "failed" };
      await channel.write(encode({ pair: { name } }));
      const reply = decode(await channel.read());
      if ((reply.refused as { reason?: unknown } | undefined)?.reason === "full") return { step: "failed", reason: "full" };
      const pending = reply.pending as Record<string, unknown> | undefined;
      const routeToken = text(pending?.routeToken);
      const record: Machine = {
        ...identity,
        id,
        name: cleanName(pending!.machine),
        host: { mldsa: channel.host.mldsa, ed25519: channel.host.ed25519 },
        routeId: text(pending!.routeId),
        token: await remote.vault.seal(new TextEncoder().encode(routeToken)),
        unconfirmed: true,
      };
      if (!decode(await channel.read()).verified) return { step: "failed" };
      await remote.vault.promote(record);
      const others = await remote.vault.machines();
      const sameName = others.some((m) => m.name === record.name && m.id !== id);
      return { step: "done", id, code: remote.secure.safetyCode(channel.host, mine), sameName };
    } finally {
      channel.close();
      channels.delete(channel);
    }
  };

  /**
   * Asks the desktop whether it still lists the key this device pinned for it.
   * A desktop from before the question closes the connection, which counts as
   * listed, so nothing changes there.
   */
  const stillListed = async (channel: Channel, pinned: Machine): Promise<boolean> => {
    const keys = remote.secure.publicKeys(await remote.vault.open(pinned.seed), pinned.edPublic);
    await channel.write(encode({ listed: toBase64url(keys.fingerprint) }));
    try {
      return decode(await channel.read()).listed !== false;
    } catch {
      return true;
    }
  };

  const run = async () => {
    const bind = await remote.vault.bind();
    if (!bind) return set({ step: "failed", reason: emailLinkGone });
    const reply = await Promise.race([remote.ask({ open: { link: code, bind: toBase64url(bind) } }), halted]);
    if (stopped) return;
    const session = text(reply.session);
    const listed = Array.isArray(reply.desktops) ? (reply.desktops as { id?: unknown; name?: unknown }[]) : [];
    const desktops: Desktop[] = listed.map((d) => ({ name: cleanName(d.name, "unnamed desktop"), state: { step: "pairing" } }));
    set({ step: "desktops", desktops });
    await Promise.all(
      listed.map(async (d, i) => {
        let result: DesktopState;
        try {
          result = await pairOne(session, text(d.id));
        } catch {
          result = { step: "failed" };
        }
        desktops[i] = { ...desktops[i]!, state: result };
        set({ step: "desktops", desktops: [...desktops] });
      }),
    );
  };
  void run().catch((e: unknown) => set({ step: "failed", reason: emailRelayText(e) }));

  return {
    get state() {
      return state;
    },
    watch(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    stop() {
      stopped = true;
      halt();
      channels.forEach((c) => c.close());
    },
  };
}
