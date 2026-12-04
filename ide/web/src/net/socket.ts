// The local transport's socket: a WebSocket to the host that served the page,
// authorised by the token the host printed in the address.
import type { Connect } from "./client.ts";

const key = "flockdeck.token";

/** Takes the token out of the address and keeps it for this browser tab. */
export function takeToken(): string | undefined {
  const m = location.hash.match(/(?:^#|&)token=([^&]+)/);
  if (m) {
    sessionStorage.setItem(key, m[1]!);
    history.replaceState(null, "", location.pathname + location.search);
  }
  return sessionStorage.getItem(key) ?? undefined;
}

export function webSocketConnect(token: string): Connect {
  return (handlers) => {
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
