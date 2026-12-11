// A link to a fake host that takes time, as the relay's does: each frame
// arrives oneWay ms after it was sent, in order, both ways. It records each
// request with when it was sent, so a test can count the round trips a
// screen waits on.
import { FrameControl } from "../../proto/ts/proto.ts";
import type { Connect } from "../src/net/client.ts";
import { decodeFrame } from "../src/net/frames.ts";

export interface Sent {
  method: string;
  at: number;
}

export interface SlowLink {
  connect: Connect;
  sent: Sent[];
  /** When the link was dialled, in performance.now() ms. */
  start: number;
  /** Bytes that have come from the host. */
  received: number;
  /**
   * Requests sent since from, leaving out those of methods in except: how
   * many, and in how many waves a round trip apart.
   */
  since(from?: number, except?: string[]): { calls: number; waves: number };
}

export function slowLink(connect: Connect, oneWay: number): SlowLink {
  const sent: Sent[] = [];
  const later = (f: () => void) => setTimeout(f, oneWay);
  const link: SlowLink = {
    sent,
    start: 0,
    received: 0,
    connect: (handlers) => {
      link.start = performance.now();
      // A socket opens after a round trip.
      let open = false;
      const held: (() => void)[] = [];
      const socket = connect({
        open: () => setTimeout(() => ((open = true), handlers.open(), held.splice(0).forEach((f) => f())), 2 * oneWay),
        message: (bytes) => {
          link.received += bytes.length;
          later(() => handlers.message(bytes));
        },
        close: (unauthorized) => later(() => handlers.close(unauthorized)),
        replace: () => later(() => handlers.replace?.()),
      });
      return {
        send: (bytes) => {
          const f = decodeFrame(bytes);
          if (f?.type === FrameControl) {
            const { method } = JSON.parse(new TextDecoder().decode(f.payload)) as { method?: string };
            if (method) sent.push({ method, at: performance.now() });
          }
          const go = () => later(() => socket.send(bytes));
          if (open) go();
          else held.push(go);
        },
        close: () => socket.close(),
      };
    },
    since(from = link.start, except = []) {
      const times = sent.filter((s) => s.at >= from && !except.includes(s.method)).map((s) => s.at);
      let waves = 0;
      let last = -Infinity;
      for (const t of times) {
        if (t - last < oneWay) continue;
        waves++;
        last = t;
      }
      return { calls: times.length, waves };
    },
  };
  return link;
}
