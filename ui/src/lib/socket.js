// socket.js is the client of the control socket, /ws/control. It opens the
// socket, hands every well-formed frame to a callback, sends commands, and
// reconnects with a backoff when the socket drops. It knows nothing of what the
// frames mean, except that a "hello" is the sign of a good connection: the
// backoff can start over after one: when a connection that said hello has then
// lasted GOOD_AFTER_MS, the next retry waits the shortest time. A socket that
// merely opens, or says hello and drops at once, keeps the delay growing, so a
// server that does that is not retried once a second for ever.
//
// With opts.upgrade (securecontrol.js) a window reached through the relay moves
// to the encrypted control socket once the plain hello offers it. The plain
// socket stays up until the encrypted one has said hello, and for as long as it
// cannot be made, and never carries what is in PLAIN_NEVER. To the caller the
// move looks like a reconnect: "connecting", "open", then the new hello.
//
// Everything it needs from outside (the WebSocket constructor and the timers)
// can be passed in, which is how the tests drive it with a fake socket and a
// fake clock.

import { PLAIN_NEVER } from "./securecontrol.js";

/** GOOD_AFTER_MS is how long a connection must last after its hello for the
 *  backoff to start over when it drops. */
export const GOOD_AFTER_MS = 5000;

const UPGRADE_BACKOFF = Object.freeze({ baseMs: 2000, factor: 2, maxMs: 30000 });

export const BACKOFF = Object.freeze({ baseMs: 1000, factor: 2, maxMs: 30000 });

/** retryDelay is how long to wait before reconnect attempt number `attempt`,
 *  counting from 0: 1 s, 2 s, 4 s, and so on up to 30 s. */
export function retryDelay(attempt, backoff = BACKOFF) {
  return Math.min(backoff.maxMs, backoff.baseMs * backoff.factor ** attempt);
}

/** controlUrl is the address of the control socket for the page at `loc`
 *  (the page's location). Through the relay the page lives under a prefix, so
 *  the path is the page's own directory and not the root. */
export function controlUrl(loc) {
  const dir = new URL(loc.pathname.replace(/[^/]*$/, ""), loc.href);
  const url = new URL("ws/control", dir);
  url.protocol = loc.protocol === "https:" ? "wss:" : "ws:";
  return url.href;
}

const OPEN = 1; // WebSocket.OPEN, which a fake socket need not carry

/** createSocket returns { start, stop, send, phase }.
 *
 *  Options:
 *    url          the socket's address (controlUrl)
 *    onFrame(msg) called with every frame that parsed to an object with a
 *                 string "type"; any other frame is dropped
 *    onPhase(phase, info) called when the phase changes; info has retryInMs
 *                 while the phase is "waiting"
 *    onDrop(raw)  optional, called with a frame that was dropped
 *    upgrade      optional, createControlUpgrade's result
 *    onSecure(status)  the encrypted connection's state: null (not wanted),
 *                 { state: "connecting" | "on" } or what upgrade's failed gave
 *    WebSocket, setTimeout, clearTimeout, now, backoff   for tests
 *
 *  The phases are "idle" (not started or stopped), "connecting", "open" and
 *  "waiting" (between attempts). */
export function createSocket(opts) {
  const WS = opts.WebSocket || globalThis.WebSocket;
  const setT = opts.setTimeout || ((fn, ms) => globalThis.setTimeout(fn, ms));
  const clearT = opts.clearTimeout || ((id) => globalThis.clearTimeout(id));
  const now = opts.now || (() => Date.now());
  const backoff = opts.backoff || BACKOFF;
  let helloAt = null; // when this connection said hello
  let ws = null;
  let timer = null;
  let attempt = 0;
  let running = false;
  let phase = "idle";

  const upgrade = opts.upgrade || null;
  let sec = null;         // the encrypted channel in use; ws is null then
  let trying = null;      // an attempt at one, beside the plain socket
  let tryTimer = null;
  let tries = 0;
  let plainLocal = false; // the plain hello said this window is not remote

  const secure = (status) => { if (upgrade && opts.onSecure) opts.onSecure(status); };

  const dropAttempt = () => {
    if (tryTimer !== null) { clearT(tryTimer); tryTimer = null; }
    if (trying) { trying.close(); trying = null; }
  };

  function tryUpgrade(plain, hello) {
    tryTimer = null;
    if (!running || ws !== plain) return;
    let channel = null;
    channel = upgrade.open(hello, {
      ready(sealedHello) {
        if (trying !== channel || ws !== plain) return;
        trying = null;
        sec = channel;
        ws = null; // so the plain socket's close is not taken for a drop
        try { plain.close(); } catch { /* already closing */ }
        tries = 0;
        helloAt = now();
        setPhase("connecting");
        setPhase("open");
        secure({ state: "on" });
        opts.onFrame(sealedHello);
      },
      frame(msg) { if (sec === channel) opts.onFrame(msg); },
      closed() {
        if (sec !== channel) return;
        sec = null;
        secure(null);
        retry();
      },
      failed(status) {
        if (trying !== channel) return;
        trying = null;
        secure(status);
        if (!status.final) tryTimer = setT(() => tryUpgrade(plain, hello), retryDelay(tries++, UPGRADE_BACKOFF));
      },
    });
    trying = channel;
  }

  const setPhase = (next, info) => {
    phase = next;
    if (opts.onPhase) opts.onPhase(next, info || {});
  };

  const retry = () => {
    if (!running) return;
    if (helloAt !== null && now() - helloAt >= GOOD_AFTER_MS) attempt = 0;
    helloAt = null;
    const retryInMs = retryDelay(attempt++, backoff);
    setPhase("waiting", { retryInMs });
    timer = setT(connect, retryInMs);
  };

  function connect() {
    timer = null;
    if (!running) return;
    setPhase("connecting");
    helloAt = null;
    plainLocal = false;
    secure(null);
    let sock;
    try {
      sock = new WS(opts.url);
    } catch {
      retry();
      return;
    }
    ws = sock;
    // Every handler asks whether this is still the current socket, so an event
    // already in flight from one that was given up on does nothing.
    sock.onopen = () => {
      if (ws === sock) setPhase("open");
    };
    sock.onmessage = (ev) => {
      if (ws !== sock) return;
      const msg = parse(ev.data);
      if (!msg) {
        if (opts.onDrop) opts.onDrop(ev.data);
        return;
      }
      if (msg.type === "hello") {
        helloAt = now();
        plainLocal = msg.remote !== true;
      }
      opts.onFrame(msg);
      // One attempt at a time; a mismatch is not tried again on this connection.
      if (upgrade && msg.type === "hello" && ws === sock && !trying && tryTimer === null && upgrade.wants(msg)) {
        secure({ state: "connecting" });
        tryUpgrade(sock, msg);
      }
    };
    sock.onclose = () => {
      if (ws !== sock) return;
      ws = null;
      dropAttempt();
      retry();
    };
    sock.onerror = () => {
      try { sock.close(); } catch { /* already closing */ }
    };
  }

  return {
    start() {
      if (running) return;
      running = true;
      attempt = 0;
      tries = 0;
      helloAt = null;
      connect();
    },
    stop() {
      running = false;
      if (timer !== null) { clearT(timer); timer = null; }
      dropAttempt();
      if (sec) { sec.close(); sec = null; }
      secure(null);
      const sock = ws;
      ws = null;
      if (sock) { try { sock.close(); } catch { /* already closed */ } }
      setPhase("idle");
    },
    /** send writes one command as JSON. It returns false, and sends nothing,
     *  when the socket is not open. */
    send(cmd) {
      if (sec) return sec.send(cmd);
      if (!ws || ws.readyState !== OPEN) return false;
      if (upgrade && !plainLocal && PLAIN_NEVER.includes(cmd.cmd)) return false;
      ws.send(JSON.stringify(cmd));
      return true;
    },
    get phase() { return phase; },
  };
}

function parse(data) {
  if (typeof data !== "string") return null;
  let msg;
  try { msg = JSON.parse(data); } catch { return null; }
  if (msg === null || typeof msg !== "object" || Array.isArray(msg) || typeof msg.type !== "string") return null;
  return msg;
}
