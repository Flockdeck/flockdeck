// Counts what a window holds that a view or session it let go of would leave
// behind: page listeners, host event listeners, store subscriptions and
// intervals.
import type { Controller } from "../src/app/controller.ts";
import { window } from "./dom.ts";

/** Counts what is held now: page listeners, host event listeners, store subscriptions and timers. */
export function holdings(app: Controller) {
  const held = new Map<string, number>();
  const add = (kind: string, n: number) => held.set(kind, (held.get(kind) ?? 0) + n);
  const wrap = <T extends object>(kind: string, target: T, on: keyof T, off?: keyof T) => {
    const was = target[on] as (...a: unknown[]) => unknown;
    (target as Record<keyof T, unknown>)[on] = function (this: unknown, ...a: unknown[]) {
      add(kind, 1);
      const result = was.apply(this, a);
      // Subscriptions hand back what ends them; listeners are ended by off.
      if (!off) {
        const end = result as () => void;
        let ended = false;
        return () => {
          if (!ended) add(kind, -1);
          ended = true;
          end();
        };
      }
      return result;
    };
    if (off) {
      const undo = target[off] as (...a: unknown[]) => unknown;
      (target as Record<keyof T, unknown>)[off] = function (this: unknown, ...a: unknown[]) {
        add(kind, -1);
        return undo.apply(this, a);
      };
    }
  };
  wrap("window listeners", window, "addEventListener", "removeEventListener");
  wrap("document listeners", window.document, "addEventListener", "removeEventListener");
  wrap("host events", app.transport, "on");
  wrap("store subscriptions", app.store, "subscribe");
  wrap("buffer subscriptions", app.buffers.store, "subscribe");
  wrap("forecast subscriptions", app.forecast.store, "subscribe");
  const intervals = new Set<unknown>();
  const set = window.setInterval.bind(window);
  const clear = window.clearInterval.bind(window);
  globalThis.setInterval = ((f: () => void, ms: number) => {
    const t = set(f, ms);
    intervals.add(t);
    return t;
  }) as typeof setInterval;
  globalThis.clearInterval = ((t: Parameters<typeof clearInterval>[0]) => {
    intervals.delete(t);
    clear(t as never);
  }) as typeof clearInterval;
  return () => new Map([...held, ["intervals", intervals.size]]);
}
