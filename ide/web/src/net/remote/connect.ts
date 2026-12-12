// The remote transport's socket: flockdeck/1 inside a relay tunnel, one
// protocol frame to a message. net/client.ts runs on it as on a WebSocket.
import type { Connect, SocketHandlers } from "../client.ts";
import { RelayError, type AskRelay, type OpenTunnel, type Tunnel } from "./relay.ts";
import { codeOf, type Channel, type Dialing, type Secure } from "./secure.ts";
import type { Machine, Vault } from "./vault.ts";

/** What the last attempt ran into (ide/docs/channel.md section 4.8). */
export type Trouble = "unreachable" | "limit" | "lapsed" | "refused" | "pending" | "version" | "host_key" | undefined;

export interface Remote {
  secure: Secure;
  vault: Vault;
  tunnels: OpenTunnel;
  /** The relay's email-pair socket (channel.md 8.3). */
  ask: AskRelay;
}

/** Opens a tunnel on the machine's route and flockdeck/1 inside it. */
export async function dialMachine(
  r: Remote,
  m: Machine,
  holding: (d: Dialing) => void = () => {},
  timeout = 20_000,
  ended: (code: number) => void = () => {},
): Promise<Channel> {
  const token = new TextDecoder().decode(await r.vault.open(m.token));
  const seed = await r.vault.open(m.seed);
  const tunnel = await r.tunnels("connect", { routeId: m.routeId, token });
  const dialing = r.secure.dial({
    seed,
    ed25519Public: m.edPublic,
    sign: r.vault.sign(m),
    send: (b) => tunnel.send(b),
    close: () => tunnel.close(),
    host: m.host,
  });
  return carry(tunnel, dialing, holding, timeout, ended);
}

/** Feeds a tunnel to a dial and waits for its channel. */
export async function carry(tunnel: Tunnel, dialing: Dialing, holding: (d: Dialing) => void = () => {}, timeout = 20_000, ended: (code: number) => void = () => {}): Promise<Channel> {
  tunnel.listen(
    (b) => dialing.push(b),
    (code) => {
      ended(code);
      dialing.end();
    },
  );
  holding(dialing);
  const timer = setTimeout(() => dialing.abort(), timeout);
  try {
    return await dialing.channel;
  } catch (e) {
    tunnel.close();
    throw e;
  } finally {
    clearTimeout(timer);
  }
}

/** The close code of a tunnel the relay ended as it restarts. */
const relayGoingAway = 1001;

export function troubleOf(error: unknown): Trouble {
  if (error instanceof RelayError) {
    // Nothing the relay says is a reason to delete anything.
    if (error.code === 4001) return "refused";
    if (error.code === 4003) return "lapsed";
    return error.code === 4008 ? "limit" : "unreachable";
  }
  const code = codeOf(error);
  if (code === "host_key" || code === "version" || code === "pending" || code === "refused") return code;
  return "unreachable";
}

export function remoteConnect(r: Remote, machine: Machine, report: (t: Trouble) => void): Connect {
  let wrongHost = false;
  return (handlers: SocketHandlers) => {
    let dialing: Dialing | undefined;
    let channel: Channel | undefined;
    let shut = false;
    // The relay closes its tunnels with 1001 as it restarts.
    let restarting = false;
    const run = async () => {
      // A changed host key stops everything: it does not retry by itself.
      if (wrongHost) return handlers.close(true);
      try {
        const c = await dialMachine(
          r,
          machine,
          (d) => {
            dialing = d;
            if (shut) d.abort();
          },
          undefined,
          (code) => (restarting = code === relayGoingAway),
        );
        if (shut) return c.close();
        channel = c;
        report(undefined);
        void c.replace.then(() => !shut && handlers.replace?.());
        handlers.open();
        for (;;) handlers.message(await c.read());
      } catch (e) {
        if (shut) return;
        if (channel) {
          channel.close();
          return handlers.close(false, restarting);
        }
        const trouble = troubleOf(e);
        wrongHost = trouble === "host_key";
        report(trouble);
        handlers.close(wrongHost);
      }
    };
    void run();
    return {
      send: (bytes) => void channel?.write(bytes).catch(() => {}), // the read fails too
      close: () => {
        if (shut) return;
        shut = true;
        if (channel) channel.close();
        else dialing?.abort();
        // As a WebSocket does, say so afterwards.
        queueMicrotask(() => handlers.close(false));
      },
    };
  };
}
