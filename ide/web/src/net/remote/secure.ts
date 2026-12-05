// The channel of ide/internal/secure, built to WebAssembly by ide/wasm. The
// types follow ide/wasm/doc.go.
export type Bytes = Uint8Array<ArrayBuffer>;

export interface HostKeys {
  mldsa: Bytes;
  ed25519: Bytes;
}

export interface Keys extends HostKeys {
  fingerprint: Bytes;
}

export interface Channel {
  role: "owner" | "watch" | "";
  host: Keys;
  read(): Promise<Bytes>;
  write(bytes: Bytes): Promise<void>;
  close(): void;
  readonly replace: Promise<void>;
  readonly closed: Promise<void>;
}

export interface Dialing {
  push(bytes: Bytes): void;
  end(): void;
  abort(): void;
  channel: Promise<Channel>;
}

export interface DialOptions {
  seed: Bytes;
  ed25519Public: Bytes;
  sign(message: Bytes): Promise<ArrayBuffer>;
  send(bytes: Bytes): void;
  close(): void;
}

export interface Backoff {
  delay(): number;
  ended(readyMs: number): void;
}

export interface Secure {
  newSeed(): Bytes;
  publicKeys(seed: Bytes, ed25519Public: Bytes): Keys;
  safetyCode(host: HostKeys, device: HostKeys): string[];
  fingerprint(keys: HostKeys): Bytes;
  /** The bytes of a grant; target is left out for a link. */
  grantMessage(g: { host: Bytes; device: Bytes; method: string; target?: Bytes; role: string; nonce: Bytes }): Bytes;
  /** The ML-DSA signature of a grant. */
  signGrant(seed: Bytes, message: Bytes): Bytes;
  backoff(): Backoff;
  dial(options: DialOptions & { host: HostKeys }): Dialing;
  dialPair(options: DialOptions & { fingerprint: Bytes }): Dialing;
}

export type SecureCode = "host_key" | "version" | "refused" | "pending" | "protocol" | "aborted";

export const codeOf = (error: unknown): string => (error as { code?: string } | undefined)?.code ?? "protocol";

declare global {
  var flockdeckSecure: Secure | undefined;
  var flockdeckSecureReady: (() => void) | undefined;
  var Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };
}

let loading: Promise<Secure> | undefined;

/** Loads wasm_exec.js and secure.wasm from this origin, once. */
export function loadSecure(): Promise<Secure> {
  loading ??= (async () => {
    await new Promise<void>((resolve, reject) => {
      const script = document.createElement("script");
      script.src = "/wasm_exec.js";
      script.onload = () => resolve();
      script.onerror = () => reject(new Error("wasm_exec.js did not load"));
      document.head.append(script);
    });
    const go = new globalThis.Go();
    const ready = new Promise<void>((r) => (globalThis.flockdeckSecureReady = r));
    const response = await fetch("/secure.wasm");
    if (!response.ok) throw new Error("secure.wasm did not load");
    const { instance } = await WebAssembly.instantiateStreaming(response, go.importObject);
    void go.run(instance);
    await ready;
    return globalThis.flockdeckSecure!;
  })();
  loading.catch(() => (loading = undefined));
  return loading;
}
