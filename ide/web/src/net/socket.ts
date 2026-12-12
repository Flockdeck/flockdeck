// The local transport's socket: a WebSocket to the host that served the page,
// authorised by the token the host printed in the address.
import type { Connect } from "./client.ts";

const key = "flockdeck.token";

/** Takes the token out of the address and keeps it for this browser tab. */
export function takeToken(): string | undefined {
  const m = location.hash.match(/(?:^#|&)token=([^&]+)/);
  if (m) {
    sessionStorage.setItem(key, m[1]!);
    history.replaceState(history.state, "", location.pathname + location.search);
  }
  return sessionStorage.getItem(key) ?? undefined;
}

/** The token in an address Flockdeck printed, if it is this page's address. */
export function tokenIn(address: string, origin: string): string | undefined {
  let url: URL;
  try {
    url = new URL(address.trim());
  } catch {
    return undefined;
  }
  if (url.origin !== origin) return undefined;
  return url.hash.match(/(?:^#|&)token=([^&]+)/)?.[1];
}

export const keepToken = (token: string): void => sessionStorage.setItem(key, token);

/** The token is read at each attempt, so that a new address can be taken up. */
export function webSocketConnect(): Connect {
  return (handlers) => {
    const token = sessionStorage.getItem(key);
    // With no token there is nothing to try.
    if (!token) {
      queueMicrotask(() => handlers.close(true));
      return { send: () => {}, close: () => {} };
    }
    const scheme = location.protocol === "https:" ? "wss://" : "ws://";
    const ws = new WebSocket(scheme + location.host + "/ws", ["flockdeck.v1", "token." + token]);
    ws.binaryType = "arraybuffer";
    let opened = false;
    ws.onopen = () => {
      opened = true;
      handlers.open();
    };
    ws.onmessage = (e) => e.data instanceof ArrayBuffer && handlers.message(new Uint8Array(e.data));
    ws.onclose = () => {
      if (opened) return handlers.close(false);
      // A refused handshake and a host that is down look the same here. A
      // host that still serves the page has refused the token or origin.
      fetch("/", { method: "HEAD", cache: "no-store" }).then(
        (r) => handlers.close(r.ok),
        () => handlers.close(false),
      );
    };
    return {
      send: (bytes) => ws.readyState === WebSocket.OPEN && ws.send(bytes),
      close: () => ws.close(),
    };
  };
}
