// The relay's side of a tunnel (ide/docs/channel.md section 8): a WebSocket whose first message
// says where to go. After the relay answers ready, binary messages are one
// byte stream.
import type { Bytes } from "./secure.ts";

export interface Tunnel {
  send(bytes: Bytes): void;
  close(): void;
  /** Receives the bytes, including any that arrived before this call. */
  listen(data: (bytes: Bytes) => void, end: () => void): void;
}

export class RelayError extends Error {
  /** The WebSocket close code: 4001 route not accepted, 4003 the account's trial or subscription has ended, 4004 not connected, 4008 limit. */
  code: number;
  constructor(code: number) {
    super("the relay closed the connection with " + code);
    this.name = "RelayError";
    this.code = code;
  }
}

export type OpenTunnel = (path: "pair" | "connect", first: object) => Promise<Tunnel>;

type Socket = Pick<WebSocket, "send" | "close" | "binaryType" | "onopen" | "onmessage" | "onclose">;

const maxMessage = 64 * 1024;

/** relay is the relay's origin, such as wss://relay.example. */
export function relayTunnels(relay: string, make: (url: string) => Socket = (url) => new WebSocket(url), timeout = 20_000): OpenTunnel {
  return (path, first) =>
    new Promise((resolve, reject) => {
      const ws = make(`${relay.replace(/\/+$/, "")}/api/ide/v1/${path}`);
      ws.binaryType = "arraybuffer";
      let ready = false;
      let ended = false;
      let data: ((bytes: Bytes) => void) | undefined;
      let end: (() => void) | undefined;
      const held: Bytes[] = [];
      const timer = setTimeout(() => ws.close(), timeout);
      ws.onopen = () => ws.send(JSON.stringify(first));
      ws.onmessage = (e: MessageEvent) => {
        if (!ready) {
          let type: unknown;
          try {
            type = JSON.parse(e.data as string).type;
          } catch {
            // anything else before ready is not the relay's protocol
          }
          if (type !== "ready") return ws.close();
          ready = true;
          clearTimeout(timer);
          return resolve({
            send(bytes) {
              for (let at = 0; at < bytes.length; at += maxMessage) ws.send(bytes.subarray(at, at + maxMessage));
            },
            close: () => ws.close(),
            listen(onData, onEnd) {
              data = onData;
              end = onEnd;
              held.splice(0).forEach(onData);
              if (ended) onEnd();
            },
          });
        }
        if (!(e.data instanceof ArrayBuffer)) return;
        const bytes = new Uint8Array(e.data);
        if (data) data(bytes);
        else held.push(bytes);
      };
      ws.onclose = (e: CloseEvent) => {
        clearTimeout(timer);
        ended = true;
        if (!ready) reject(new RelayError(e.code));
        else end?.();
      };
    });
}
