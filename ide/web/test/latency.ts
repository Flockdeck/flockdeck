// A link to a fake host that takes time, as the relay's does: each frame
// arrives oneWay ms after it was sent, in order, both ways. It records each
// request with when it was sent and its wave, so a test can count the round
// trips a screen waits on. Waves follow cause, not the clock: a request is
// one wave after the latest one the host had seen when it sent what the
// window last received, so a slow machine does not change the count.
import { FrameControl } from "../../proto/ts/proto.ts";
import type { Connect } from "../src/net/client.ts";
import { decodeFrame } from "../src/net/frames.ts";

export interface Sent {
  method: string;
  at: number;
  wave: number;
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
   * many, and in how many waves.
   */
  since(from?: number, except?: string[]): { calls: number; waves: number };
  /** Resolves once nothing has crossed the link for quietFor ms. */
  quiet(): Promise<void>;
}

export function slowLink(connect: Connect, oneWay: number): SlowLink {
  const sent: Sent[] = [];
  // The wave of what the window has received, and the latest wave the host
  // has received.
  let windowWave = 0;
  let hostWave = 0;
  let crossing = 0;
  let lastCrossed = 0;
  const later = (f: () => void) => {
    crossing++;
    setTimeout(() => {
      crossing--;
      lastCrossed = performance.now();
      f();
    }, oneWay);
  };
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
          const wave = hostWave;
          later(() => {
            windowWave = Math.max(windowWave, wave);
            handlers.message(bytes);
          });
        },
        close: (unauthorized) => later(() => handlers.close(unauthorized)),
        replace: () => later(() => handlers.replace?.()),
      });
      return {
        send: (bytes) => {
          const f = decodeFrame(bytes);
          let wave = windowWave;
          if (f?.type === FrameControl) {
            const { method } = JSON.parse(new TextDecoder().decode(f.payload)) as { method?: string };
            if (method) sent.push({ method, at: performance.now(), wave: (wave = windowWave + 1) });
          }
          const go = () =>
            later(() => {
              hostWave = Math.max(hostWave, wave);
              socket.send(bytes);
            });
          if (open) go();
          else held.push(go);
        },
        close: () => socket.close(),
      };
    },
    since(from = link.start, except = []) {
      const picked = sent.filter((s) => s.at >= from && !except.includes(s.method));
      return { calls: picked.length, waves: new Set(picked.map((s) => s.wave)).size };
    },
    async quiet() {
      const quietFor = 4 * oneWay;
      while (crossing > 0 || performance.now() - lastCrossed < quietFor) {
        await new Promise((r) => setTimeout(r, crossing > 0 ? oneWay : Math.max(1, lastCrossed + quietFor - performance.now())));
      }
    },
  };
  return link;
}
