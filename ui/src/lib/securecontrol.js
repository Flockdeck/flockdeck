// securecontrol.js moves the control socket of a window reached through the
// relay onto /ws/control-e2e (internal/server/control_e2e.go), where every
// message both ways is end-to-end sealed. socket.js decides when: it connects
// plain /ws/control first, and asks here once that socket's hello offers it.
//
// The order on the wire: the 65 byte handshake hello as one binary frame, one
// binary frame back, then only sealed frames of 0x01 and the JSON of one
// message. This window speaks first, with its clientHello.
//
// There is no way back to plaintext from here: a frame that is not as above
// closes the socket, and PLAIN_NEVER names what the plain socket of a remote
// window never carries, whether or not this one was made.
import { capsOf, clientHello } from "./apiversion.js";
import { loadE2E as defaultLoadE2E } from "./load-script.js";

/** The commands a relay window never sends on the plain socket. The same list as
 *  the desktop's relayRefusedCommands (internal/server/relayscrub.go). */
export const PLAIN_NEVER = Object.freeze(["sendPrompt", "recordPane", "remoteRevoke", "remoteRename", "remoteReconnect",
  "remotePair", "commit", "gitPush", "gitPull", "ghPRComment", "ghIssueComment", "deskConfirmAnswer", "startAgent"]);

/** SETUP_MS bounds one attempt, from the start to the sealed hello. */
export const SETUP_MS = 15000;

const REFUSED = 1008;
const TAG_TEXT = 1;
const OPEN = 1;

/** controlE2EUrl is the encrypted socket's address for the page at `loc`. */
export function controlE2EUrl(loc) {
  const dir = new URL(loc.pathname.replace(/[^/]*$/, ""), loc.href);
  const url = new URL("ws/control-e2e", dir);
  url.protocol = loc.protocol === "https:" ? "wss:" : "ws:";
  return url.href;
}

/** createControlUpgrade returns { wants(hello), open(hello, on) }.
 *
 *  open makes one attempt and returns { send(cmd), close() }. It calls
 *  on.ready(hello) when the sealed hello arrives, on.frame(msg) for every
 *  later message, on.closed() when a ready socket ends, and on.failed(status)
 *  when the attempt ends before it was ready. status is { state, code, reason,
 *  final }: state is "unverified" (refused), "mismatch" (the machine's key is
 *  not the pinned one; final) or "failed"; code is the one to compare on that
 *  machine, computed here from this window's key.
 *
 *  Options: url, scope (what the host key is pinned under), loadE2E, WebSocket,
 *  setTimeout, clearTimeout. */
export function createControlUpgrade(opts) {
  const load = opts.loadE2E || (() => defaultLoadE2E());
  const setT = opts.setTimeout || ((fn, ms) => globalThis.setTimeout(fn, ms));
  const clearT = opts.clearTimeout || ((id) => globalThis.clearTimeout(id));

  const wants = (hello) => !!hello && hello.remote === true && hello.role !== "viewer"
    && typeof hello.e2ePublicKey === "string" && hello.e2ePublicKey !== "" && capsOf(hello).includes("controlE2E");

  function open(plainHello, on) {
    const WS = opts.WebSocket || globalThis.WebSocket;
    const enc = new TextEncoder();
    const dec = new TextDecoder();
    let sock = null;
    let session = null;
    let ready = false;
    let over = false;
    let code = "";
    let timer = null;
    let sendChain = Promise.resolve();
    let recvChain = Promise.resolve();

    const stop = () => {
      over = true;
      if (timer !== null) { clearT(timer); timer = null; }
      if (sock) { try { sock.close(); } catch { /* already closed */ } }
    };
    // end is every way the attempt or socket ends other than close(), told once.
    const end = (state, reason, final = false) => {
      if (over) return;
      stop();
      if (ready) on.closed();
      else on.failed({ state, code, reason, final });
    };

    const send = (msg) => {
      if (over || !session || !sock || sock.readyState !== OPEN) return false;
      const json = enc.encode(JSON.stringify(msg));
      const plain = new Uint8Array(json.length + 1);
      plain[0] = TAG_TEXT;
      plain.set(json, 1);
      // Chained, so frames leave in the order seal numbered them.
      sendChain = sendChain.then(() => session.seal(plain)).then((frame) => {
        if (!over) sock.send(frame);
      }).catch((err) => {
        console.error("e2e: could not send on the control socket", err);
        end("failed", "a message could not be sealed or sent");
      });
      return true;
    };

    const receive = async (data, handshake, pin, hostKey, E) => {
      if (over) return;
      if (typeof data === "string") throw new Error("a text frame on the encrypted control socket");
      const bytes = new Uint8Array(data);
      if (!session) {
        session = await handshake.finish(bytes);
        send(clientHello());
        return;
      }
      const plain = await session.open(bytes);
      if (plain[0] !== TAG_TEXT) throw new Error("a frame not tagged as text");
      const msg = JSON.parse(dec.decode(plain.subarray(1)));
      if (over || !msg || typeof msg.type !== "string") return;
      if (ready) { on.frame(msg); return; }
      if (msg.type !== "hello") throw new Error("the first sealed message is not a hello");
      // The desktop proved it holds the key, and took this window's: pin it.
      if (!pin) await E.pinHostKey(opts.scope, hostKey);
      if (over) return;
      ready = true;
      clearT(timer);
      timer = null;
      on.ready(msg);
    };

    const begin = async () => {
      const E = await load();
      if (await E.ensureRegistered() === false) return end("failed", "this window's key could not be registered with the relay");
      const identity = await E.getIdentity();
      if (!identity) return end("failed", "this browser cannot keep a key", true);
      const pin = await E.getHostPin(opts.scope);
      const offered = plainHello.e2ePublicKey;
      code = await E.fingerprint(identity.publicKeyRaw, E.decodePublicKeyRaw(offered));
      if (over) return;
      if (pin && pin !== offered) return end("mismatch", "this machine's key is not the one this window saved", true);
      const hostKey = pin || offered;
      const { handshake, hello } = await E.startControlHandshake(identity, hostKey);
      if (over) return;
      sock = new WS(opts.url);
      sock.binaryType = "arraybuffer";
      sock.onopen = () => { if (!over) sock.send(hello); };
      sock.onmessage = (ev) => {
        // One at a time, in arrival order. Nothing after a bad frame is read.
        recvChain = recvChain.then(() => receive(ev.data, handshake, pin, hostKey, E)).catch((err) => {
          console.error("e2e: the control socket failed", err);
          end("failed", "a frame from the desktop did not check out");
        });
      };
      sock.onclose = (ev) => {
        // Frames already here are read first.
        recvChain = recvChain.then(() => {
          if (ev && ev.code === REFUSED) end("unverified", ev.reason || "the connection was refused");
          else end("failed", "the connection closed");
        });
      };
      sock.onerror = () => {
        try { sock.close(); } catch { /* already closing */ }
      };
    };

    timer = setT(() => { timer = null; end("failed", "the desktop did not answer in time"); }, SETUP_MS);
    begin().catch((err) => {
      console.error("e2e: could not set up the encrypted control socket", err);
      end("failed", "it could not be set up in this browser");
    });
    return { send, close: stop };
  }

  return { wants, open };
}
