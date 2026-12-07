// Runs ide/wasm under node as a browser would, over TCP in place of the relay,
// against the host of interop_test.go.
//   node interop.mjs wasm_exec.js secure.wasm port hostMldsaHex hostEdHex linkHex
import { readFileSync } from "node:fs";
import { connect } from "node:net";
import { pathToFileURL } from "node:url";
import { webcrypto } from "node:crypto";

const [execJS, wasm, port, hostMldsa, hostEd, link] = process.argv.slice(2);
const bytes = (hex) => new Uint8Array(Buffer.from(hex, "hex"));
const hex = (b) => Buffer.from(b).toString("hex");

await import(pathToFileURL(execJS).href);
const go = new globalThis.Go();
const ready = new Promise((r) => (globalThis.flockdeckSecureReady = r));
const { instance } = await WebAssembly.instantiate(readFileSync(wasm), go.importObject);
go.run(instance);
await ready;
const secure = globalThis.flockdeckSecure;

const pair = await webcrypto.subtle.generateKey({ name: "Ed25519" }, false, ["sign", "verify"]);
const ed25519Public = new Uint8Array(await webcrypto.subtle.exportKey("raw", pair.publicKey));
const identity = {
  seed: secure.newSeed(),
  ed25519Public,
  sign: (message) => webcrypto.subtle.sign({ name: "Ed25519" }, pair.privateKey, message),
};
const mine = secure.publicKeys(identity.seed, ed25519Public);
const host = { mldsa: bytes(hostMldsa), ed25519: bytes(hostEd) };

function open(how, extra) {
  const socket = connect(Number(port), "127.0.0.1");
  const t = secure[how]({
    ...identity,
    ...extra,
    send: (b) => socket.write(b),
    close: () => socket.end(),
  });
  socket.on("data", (d) => t.push(new Uint8Array(d)));
  socket.on("close", () => t.end());
  socket.on("error", () => t.end());
  return t.channel;
}

async function echo(c, size) {
  const message = new Uint8Array(size).map((_, i) => i % 251);
  await c.write(message);
  const back = await c.read();
  if (hex(back) !== hex(message)) throw new Error("echo differs at " + size);
}

// The host serves these in order: a pairing connection, then flockdeck/1.
// A grant (channel.md 6.4) as the browser forms and signs it.
const grant = secure.grantMessage({
  host: bytes(link),
  device: mine.fingerprint,
  method: "devices.setRole",
  target: mine.fingerprint,
  role: "owner",
  nonce: new Uint8Array(32).fill(6),
});
const grantSig = secure.signGrant(identity.seed, grant);
const grantEd = new Uint8Array(await identity.sign(grant));

const p = await open("dialPair", { fingerprint: bytes(link) });
await echo(p, 100);
const code = secure.safetyCode(p.host, mine).join(" ");
p.close();

const c = await open("dial", { host });
for (const size of [5, 70000, 1048581]) await echo(c, size);
const role = c.role;
c.close();
await c.closed;

const other = secure.publicKeys(secure.newSeed(), ed25519Public);
let wrongPin = "";
try {
  await open("dial", { host: { mldsa: other.mldsa, ed25519: host.ed25519 } });
} catch (e) {
  wrongPin = e.code;
}
console.log(JSON.stringify({ role, code, wrongPin, grant: hex(grant), grantSig: hex(grantSig), grantEd: hex(grantEd) }));
process.exit(0);
