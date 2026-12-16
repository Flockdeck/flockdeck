// Pairing, from the link to the stored pin (ide/docs/channel.md sections 5.2 and 5.5).
import { carry, dialMachine, troubleOf, type Remote, type Trouble } from "../net/remote/connect.ts";
import { RelayError } from "../net/remote/relay.ts";
import { lapsedText } from "../devices/model.ts";
import { cleanName } from "../net/remote/name.ts";
import { fromBase64url } from "../net/remote/text.ts";
import { codeOf, type Channel, type Dialing, type Keys } from "../net/remote/secure.ts";
import { hostId, UnsupportedBrowser, type Machine } from "../net/remote/vault.ts";
import { retryOnReturn, type Page } from "../net/wake.ts";
import type { PairLink } from "./link.ts";
import type { Passkey } from "./passkey.ts";

/**
 * What a failed pairing says, unless it has a reason of its own. The relay
 * says the same of a link that was used, one that expired and one whose
 * desktop is not connected. channel.md 5.6 quotes it.
 */
export const linkFailed = "This link no longer works. Check that Flockdeck is running on your desktop, then make a new link there with Pair a device or flockdeck remote pair.";

/** Where to make a link, for the texts below. */
const newLinkOn = (machine: string) => `make a new link on ${machine} with Pair a device or flockdeck remote pair`;

/** What a pairing says when the relay could not be reached, refused at a limit, or the account has lapsed. */
export function relayTroubleText(trouble: Trouble, again: string): string | undefined {
  if (trouble === "lapsed") return lapsedText;
  if (trouble === "limit") return `Too many tries. Wait a few minutes, then ${again}.`;
  if (trouble === "relay" || trouble === "unreachable") return `Could not reach Flockdeck Remote. Check that this device is online, then ${again}.`;
  return undefined;
}

/**
 * What a link pairing that did not start says. The relay closes with 4004
 * for a link that opens nothing; every other close of its own is about the
 * relay or the connection, and the link may still work.
 */
function failedText(e: unknown): string {
  if (e instanceof UnsupportedBrowser) return e.message;
  if (e instanceof RelayError && e.code !== 4004) return relayTroubleText(troubleOf(e), "open the pairing link again") ?? linkFailed;
  return linkFailed;
}

export type PairState =
  | { step: "creating" }
  /** The safety code is up and neither button has been chosen. */
  | { step: "code"; machine: string; code: string[]; sameName: boolean }
  /** Matched here, and the code stays up while the machine is checked. */
  | { step: "waiting"; machine: string; code: string[] }
  | { step: "done"; id: string; machine: string }
  | { step: "failed"; reason?: string }
  | { step: "mismatch" }
  | { step: "mismatchAfterYes"; machine: string; deviceName: string }
  | { step: "wrongHost" }
  | { step: "outdated" };

interface PairOptions {
  passkey?: (deviceName: string) => Promise<Passkey | undefined>;
  /** Between attempts to learn the answer once the pairing connection is gone. */
  pollMs?: number;
  /** How long to wait for the host to answer "It does not match". */
  abortMs?: number;
  now?: () => number;
  /** Runs run after ms, and returns what cancels it. */
  later?: (run: () => void, ms: number) => () => void;
  /** While it is hidden nothing is polled; shown again, it polls at once. */
  page?: Page;
}

/** The longest wait between polls while the relay cannot be reached. */
const maxPollMs = 60_000;

const timeout = (run: () => void, ms: number) => {
  const t = setTimeout(run, ms);
  return () => clearTimeout(t);
};

export interface Pairing {
  readonly state: PairState;
  watch(listener: (s: PairState) => void): () => void;
  matches(): Promise<void>;
  doesNotMatch(): Promise<void>;
  /** Leaves the screen. Nothing stored is removed. */
  stop(): void;
}

const encode = (v: unknown) => new TextEncoder().encode(JSON.stringify(v));
const decode = (b: Uint8Array): Record<string, unknown> => {
  const v: unknown = JSON.parse(new TextDecoder().decode(b));
  return v && typeof v === "object" ? (v as Record<string, unknown>) : {};
};
const text = (v: unknown): string => {
  if (typeof v !== "string" || v === "") throw new Error("Unexpected reply from the machine. Reload and try again.");
  return v;
};

function core(remote: Remote, options: PairOptions) {
  const listeners = new Set<(s: PairState) => void>();
  const now = options.now ?? Date.now;
  const later = options.later ?? timeout;
  const page = options.page ?? (typeof window === "undefined" ? undefined : window);
  const basePollMs = options.pollMs ?? 3000;
  let pollMs = basePollMs;
  let state: PairState = { step: "creating" };
  let record: Machine | undefined;
  let channel: Channel | undefined;
  let dialing: Dialing | undefined;
  let verified = false;
  let matched = false;
  let over = false; // an end state: nothing moves it again
  let stopped = false;
  let cancelPoll = () => {};
  let unwatchPage: (() => void) | undefined;
  let asking = false; // a poll's dial is out
  let answer: ((v: "refused" | "other") => void) | undefined; // set once "It does not match" is chosen

  const set = (next: PairState) => {
    if (over || stopped) return;
    over = !["creating", "code", "waiting"].includes(next.step);
    state = next;
    listeners.forEach((l) => l(next));
    if (over) {
      quiet();
      channel?.close();
    }
  };

  const quiet = () => {
    cancelPoll();
    unwatchPage?.();
    unwatchPage = undefined;
  };

  const finish = async () => {
    if (!verified || !matched || !record || answer) return;
    await remote.vault.promote(record);
    set({ step: "done", id: record.id, machine: record.name });
  };

  // Only an answer inside the channel removes keys; no error does.
  const verdict = async (message: Record<string, unknown>) => {
    if (message.verified) {
      verified = true;
      if (answer) return answer("other");
      await finish();
    } else if (message.refused) {
      if (answer) return answer("refused");
      await remote.vault.dropPending(record!.id);
      set({ step: "failed", reason: `${record!.name} did not accept this device. To pair it, ${newLinkOn(record!.name)}.` });
    }
  };

  // Section 5.2 step 10: with the pairing connection gone, flockdeck/1 says.
  const ask = async () => {
    if (over || stopped || verified || answer || asking || page?.document.visibilityState === "hidden") return;
    asking = true;
    const expired = record!.expiresAt !== undefined && now() > Date.parse(record!.expiresAt);
    try {
      (await dialMachine(remote, record!)).close();
      verified = true;
      await finish();
    } catch (e) {
      const trouble = troubleOf(e);
      if (trouble === "host_key") return set({ step: "wrongHost" });
      if (trouble === "version") return set({ step: "outdated" });
      const unreached = trouble === "relay" || trouble === "unreachable" || trouble === "limit" || trouble === "lapsed";
      if (expired) {
        // The machine answered and the pairing has expired, so the keys are of no use.
        // An unreachable relay says nothing: the pairing may have been verified in time.
        const name = record!.name;
        if (!unreached || !matched) {
          if (!unreached) await remote.vault.dropPending(record!.id);
          return set({ step: "failed", reason: `The pairing expired before ${name} verified this device. To pair it, ${newLinkOn(name)}, and verify it there.` });
        }
        // Kept, and offered again on the first screen.
        return set({ step: "failed", reason: `Could not reach ${name} before the pairing expired. Check that Flockdeck is running there, then go back and choose Continue pairing with ${name}.` });
      }
      pollMs = unreached ? Math.min(pollMs * 2, maxPollMs) : basePollMs;
      poll();
    } finally {
      asking = false;
    }
  };

  const poll = () => {
    cancelPoll();
    if (over || stopped || verified || answer) return;
    unwatchPage ??= page && retryOnReturn(page, () => (cancelPoll(), void ask()));
    cancelPoll = later(() => void ask(), pollMs);
  };

  const listen = async () => {
    try {
      for (;;) await verdict(decode(await channel!.read()));
    } catch {
      answer?.("other");
      poll();
    }
  };

  const showCode = async (hostKeys: Keys, mine: Keys) => {
    const others = await remote.vault.machines();
    set({
      step: "code",
      machine: record!.name,
      code: remote.secure.safetyCode(hostKeys, mine),
      sameName: others.some((m) => m.name === record!.name && m.id !== record!.id),
    });
  };

  const pairing: Pairing = {
    get state() {
      return state;
    },
    watch(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    async matches() {
      if (state.step !== "code") return;
      matched = true;
      record = { ...record!, matched: true };
      set({ step: "waiting", machine: record.name, code: state.code });
      await remote.vault.savePending(record);
      await finish();
    },
    async doesNotMatch() {
      if (state.step !== "code" && state.step !== "waiting") return;
      const { name, deviceName, id } = record!;
      quiet();
      let result: "refused" | "other" = "other";
      if (!verified && channel) {
        const heard = new Promise<"refused" | "other">((resolve) => {
          answer = resolve;
          setTimeout(() => resolve("other"), options.abortMs ?? 5000);
        });
        try {
          await channel.write(encode({ abort: "mismatch" }));
          result = await heard;
        } catch {
          // the connection is gone, so what the host did is not known
        }
      }
      answer ??= () => {};
      await remote.vault.dropPending(id);
      // Unless the host said it removed the device, it may have verified it.
      set(result === "refused" && !verified ? { step: "mismatch" } : { step: "mismatchAfterYes", machine: name, deviceName });
    },
    stop() {
      stopped = true;
      quiet();
      dialing?.abort();
      channel?.close();
    },
  };

  const fail = (e: unknown) => {
    if (codeOf(e) === "host_key") return set({ step: "wrongHost" });
    if (codeOf(e) === "version") return set({ step: "outdated" });
    set({ step: "failed", reason: failedText(e) });
  };

  return {
    pairing,
    fail,
    async start(link: PairLink, deviceName: string) {
      const identity = await remote.vault.newIdentity(remote.secure, deviceName);
      const passkey = await (options.passkey ?? (async () => undefined))(deviceName);
      const seed = await remote.vault.open(identity.seed);
      if (stopped) return;
      const tunnel = await remote.tunnels("pair", { rendezvous: link.rendezvous });
      channel = await carry(
        tunnel,
        remote.secure.dialPair({
          seed,
          ed25519Public: identity.edPublic,
          sign: remote.vault.sign(identity),
          send: (b) => tunnel.send(b),
          close: () => tunnel.close(),
          fingerprint: link.fingerprint,
        }),
        (d) => (dialing = d),
      );
      if (stopped) return channel.close();
      // The host has now proved the link's fingerprint, so the secret may go.
      await channel.write(encode({ pair: { secret: link.secret, name: deviceName, ...(passkey && { passkey }) } }));
      const reply = decode(await channel.read()).pending as Record<string, unknown> | undefined;
      const routeToken = text(reply?.routeToken);
      record = {
        ...identity,
        id: hostId(link.fingerprint),
        name: cleanName(reply!.machine),
        host: { mldsa: channel.host.mldsa, ed25519: channel.host.ed25519 },
        routeId: text(reply!.routeId),
        token: await remote.vault.seal(new TextEncoder().encode(routeToken)),
        expiresAt: text(reply!.expiresAt),
        matched: false,
      };
      // Kept beside any pin already stored, which stays as it is.
      await remote.vault.savePending(record);
      await showCode(channel.host, remote.secure.publicKeys(seed, identity.edPublic));
      void listen();
    },
    /** Takes up a pairing that a reload interrupted. */
    async resume(m: Machine) {
      record = m;
      matched = m.matched === true;
      const mine = remote.secure.publicKeys(await remote.vault.open(m.seed), m.edPublic);
      const host = { ...m.host, fingerprint: fromBase64url(m.id)! };
      if (matched) set({ step: "waiting", machine: m.name, code: remote.secure.safetyCode(host, mine) });
      else await showCode(host, mine);
      poll();
    },
  };
}

export function startPairing(remote: Remote, link: PairLink, deviceName: string, options: PairOptions = {}): Pairing {
  const c = core(remote, options);
  void c.start(link, cleanName(deviceName, "unnamed device")).catch(c.fail);
  return c.pairing;
}

export function resumePairing(remote: Remote, m: Machine, options: PairOptions = {}): Pairing {
  const c = core(remote, options);
  void c.resume(m).catch(c.fail);
  return c.pairing;
}
