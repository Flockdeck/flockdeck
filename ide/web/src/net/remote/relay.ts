// The relay's side of a tunnel (ide/docs/channel.md section 8): a WebSocket whose first message
// says where to go. After the relay answers ready, binary messages are one
// byte stream.
import type { Bytes } from "./secure.ts";

export interface Tunnel {
  send(bytes: Bytes): void;
  close(): void;
  /** Receives the bytes, including any that arrived before this call, and the
   * close code once the relay ends the tunnel. */
  listen(data: (bytes: Bytes) => void, end: (code: number) => void): void;
}

export class RelayError extends Error {
  /** The WebSocket close code: 4001 route not accepted, 4003 the account's trial or subscription has ended, 4004 not connected, 4008 limit. */
  code: number;
  /** Whether the relay's socket opened: if not, the relay itself was not reached. */
  reached: boolean;
  constructor(code: number, reached = true) {
    super("the relay closed the connection with " + code);
    this.name = "RelayError";
    this.code = code;
    this.reached = reached;
  }
}

export type OpenTunnel = (path: "pair" | "connect" | "email-pair/connect", first: object) => Promise<Tunnel>;

/** Sends one message on the relay's email-pair socket and resolves with its one answer. */
export type AskRelay = (first: object) => Promise<Record<string, unknown>>;

type Socket = Pick<WebSocket, "send" | "close" | "binaryType" | "onopen" | "onmessage" | "onclose">;

const maxMessage = 64 * 1024;

/** The email-pair socket of channel.md 8.3: one message each way, then a close. */
export function relayAsk(relay: string, make: (url: string) => Socket = (url) => new WebSocket(url), timeout = 20_000): AskRelay {
  return (first) =>
    new Promise((resolve, reject) => {
      const ws = make(`${relay.replace(/\/+$/, "")}/api/ide/v1/email-pair`);
      let answered = false;
      let opened = false;
      const timer = setTimeout(() => ws.close(), timeout);
      ws.onopen = () => ((opened = true), ws.send(JSON.stringify(first)));
      ws.onmessage = (e: MessageEvent) => {
        try {
          const v: unknown = JSON.parse(e.data as string);
          if (!v || typeof v !== "object") throw new Error("not an object");
          answered = true;
          clearTimeout(timer);
          resolve(v as Record<string, unknown>);
        } catch {
          ws.close();
        }
      };
      ws.onclose = (e: CloseEvent) => {
        clearTimeout(timer);
        if (!answered) reject(new RelayError(e.code, opened));
      };
    });
}

/** relay is the relay's origin, such as wss://relay.example. */
export function relayTunnels(relay: string, make: (url: string) => Socket = (url) => new WebSocket(url), timeout = 20_000): OpenTunnel {
  return (path, first) =>
    new Promise((resolve, reject) => {
      const ws = make(`${relay.replace(/\/+$/, "")}/api/ide/v1/${path}`);
      ws.binaryType = "arraybuffer";
      let ready = false;
      let ended: number | undefined;
      let data: ((bytes: Bytes) => void) | undefined;
      let end: ((code: number) => void) | undefined;
      const held: Bytes[] = [];
      let opened = false;
      const timer = setTimeout(() => ws.close(), timeout);
      ws.onopen = () => ((opened = true), ws.send(JSON.stringify(first)));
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
              if (ended !== undefined) onEnd(ended);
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
        ended = e.code;
        if (!ready) reject(new RelayError(e.code, opened));
        else end?.(e.code);
      };
    });
}
