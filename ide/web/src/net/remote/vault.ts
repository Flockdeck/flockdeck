// What a browser keeps about each machine (ide/docs/channel.md section 3): the pinned host keys,
// an Ed25519 key that cannot be exported, and the ML-DSA seed and route token
// encrypted under an AES key that cannot be exported either. Nothing here goes
// into localStorage, sessionStorage, a cookie or an address.
import type { Bytes, HostKeys, Secure } from "./secure.ts";
import { toBase64url } from "./text.ts";

export type Store = "machines" | "pending" | "keys";

export interface KeyValue {
  get(store: Store, key: string): Promise<unknown>;
  all(store: Store): Promise<unknown[]>;
  put(store: Store, key: string, value: unknown): Promise<void>;
  /** Stores only if the key is free, and returns whatever is then there. */
  add(store: Store, key: string, value: unknown): Promise<unknown>;
  delete(store: Store, key: string): Promise<void>;
}

export interface Sealed {
  iv: Bytes;
  data: Bytes;
}

interface Identity {
  deviceName: string;
  edPrivate: CryptoKey;
  edPublic: Bytes;
  seed: Sealed;
}

export interface Machine extends Identity {
  /** The host's fingerprint, base64url. It is the pin's name. */
  id: string;
  name: string;
  host: HostKeys;
  routeId: string;
  token: Sealed;
  /** While pending: whether the user has chosen "It matches". */
  matched?: boolean;
  /**
   * Paired by email, whose safety code has not been compared on this device:
   * the relay joined the connection the host's keys came from (channel.md 5.7).
   */
  unconfirmed?: boolean;
  expiresAt?: string;
}

export class UnsupportedBrowser extends Error {}

/** The browser keeps its storage from this page, as some private windows do. */
export class StorageUnavailable extends Error {
  constructor() {
    super("Could not open browser storage. Pair from a normal window, not a private one.");
  }
}

export interface Vault {
  machines(): Promise<Machine[]>;
  pending(): Promise<Machine[]>;
  machine(id: string): Promise<Machine | undefined>;
  /** A new identity. Nothing is stored until savePending. */
  newIdentity(secure: Secure, deviceName: string): Promise<Identity>;
  seal(bytes: Bytes): Promise<Sealed>;
  open(sealed: Sealed): Promise<Bytes>;
  sign(identity: Identity): (message: Bytes) => Promise<ArrayBuffer>;
  savePending(m: Machine): Promise<void>;
  /** The pairing is verified and matched: it becomes the stored pin. */
  promote(m: Machine): Promise<void>;
  dropPending(id: string): Promise<void>;
  /** The person compared a machine's safety code: it is no longer unconfirmed. */
  confirm(id: string): Promise<void>;
  /** "Forget this machine", which is the only thing that removes a pin. */
  forget(id: string): Promise<void>;
  /** Keeps the binding secret of a pairing by email, for the tab the emailed link opens. */
  keepBind(bind: Bytes): Promise<void>;
  /** The binding secret kept last, if any. */
  bind(): Promise<Bytes | undefined>;
  /**
   * Asks the browser not to clear the pins to free space, when there are pins
   * and it may still clear them. Never rejects; nothing waits on the answer.
   */
  keep(): Promise<void>;
}

/** The part of the browser's storage manager that decides whether it may clear this page's storage. */
export interface Persistence {
  persisted(): Promise<boolean>;
  persist(): Promise<boolean>;
}

/** navigator.storage, or undefined in a browser without both calls. */
export function browserPersistence(storage: Partial<Persistence> | undefined = globalThis.navigator?.storage): Persistence | undefined {
  if (typeof storage?.persist !== "function" || typeof storage.persisted !== "function") return undefined;
  return { persisted: () => storage.persisted!(), persist: () => storage.persist!() };
}

export const hostId = (fingerprint: Uint8Array): string => toBase64url(fingerprint);

export function createVault(db: KeyValue, persistence?: Persistence, subtle: SubtleCrypto = crypto.subtle): Vault {
  let key: Promise<CryptoKey> | undefined;
  const aes = () =>
    (key ??= (async () => {
      const held = (await db.get("keys", "aes")) as CryptoKey | undefined;
      if (held) return held;
      const made = await subtle.generateKey({ name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
      // Another tab may have stored one meanwhile: the first one stays.
      return (await db.add("keys", "aes", made)) as CryptoKey;
    })());

  const seal = async (bytes: Bytes): Promise<Sealed> => {
    const iv = crypto.getRandomValues(new Uint8Array(12));
    return { iv, data: new Uint8Array(await subtle.encrypt({ name: "AES-GCM", iv }, await aes(), bytes)) };
  };

  const keep = async () => {
    if (!persistence) return;
    try {
      if ((await db.all("machines")).length === 0 || (await persistence.persisted())) return;
      await persistence.persist();
    } catch {
      // The browser may refuse or fail to answer. The pins are stored either way,
      // and there is nothing for the user to do about it.
    }
  };

  return {
    machines: async () => (await db.all("machines")) as Machine[],
    pending: async () => (await db.all("pending")) as Machine[],
    machine: async (id) => (await db.get("machines", id)) as Machine | undefined,
    async newIdentity(secure, deviceName) {
      let pair: CryptoKeyPair;
      try {
        pair = (await subtle.generateKey({ name: "Ed25519" }, false, ["sign", "verify"])) as CryptoKeyPair;
      } catch {
        // There is no fallback to a key that script can read.
        throw new UnsupportedBrowser("This browser cannot hold the keys pairing needs. Update it and try again.");
      }
      return {
        deviceName,
        edPrivate: pair.privateKey,
        edPublic: new Uint8Array(await subtle.exportKey("raw", pair.publicKey)),
        seed: await seal(secure.newSeed()),
      };
    },
    seal,
    open: async (s) => new Uint8Array(await subtle.decrypt({ name: "AES-GCM", iv: s.iv }, await aes(), s.data)),
    sign: (identity) => (message) => subtle.sign({ name: "Ed25519" }, identity.edPrivate, message),
    savePending: (m) => db.put("pending", m.id, m),
    async promote(m) {
      const { matched: _, expiresAt: __, ...pin } = m;
      await db.put("machines", m.id, pin);
      await db.delete("pending", m.id);
      void keep();
    },
    dropPending: (id) => db.delete("pending", id),
    async confirm(id) {
      const m = (await db.get("machines", id)) as Machine | undefined;
      if (!m?.unconfirmed) return;
      const { unconfirmed: _, ...pin } = m;
      await db.put("machines", id, pin);
    },
    async forget(id) {
      await db.delete("machines", id);
      await db.delete("pending", id);
    },
    keepBind: async (bind) => db.put("keys", "email-pair", await seal(bind)),
    async bind() {
      const sealed = (await db.get("keys", "email-pair")) as Sealed | undefined;
      return sealed && new Uint8Array(await subtle.decrypt({ name: "AES-GCM", iv: sealed.iv }, await aes(), sealed.data));
    },
    keep,
  };
}

const stores: Store[] = ["machines", "pending", "keys"];

export function indexedKeyValue(name = "flockdeck-remote"): KeyValue {
  const opened = new Promise<IDBDatabase>((resolve, reject) => {
    // Missing altogether in some browsers' private windows, and refused in others.
    if (typeof indexedDB === "undefined") return reject(new StorageUnavailable());
    const r = indexedDB.open(name, 1);
    r.onupgradeneeded = () => stores.forEach((s) => r.result.createObjectStore(s));
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(new StorageUnavailable());
  });
  // Resolves when the transaction has committed, not when the request has.
  const run = async <T>(store: Store, mode: IDBTransactionMode, act: (s: IDBObjectStore) => () => T): Promise<T> => {
    const tx = (await opened).transaction(store, mode);
    const result = act(tx.objectStore(store));
    return new Promise((resolve, reject) => {
      tx.oncomplete = () => resolve(result());
      tx.onerror = tx.onabort = () => reject(tx.error);
    });
  };
  return {
    get: (s, k) => run(s, "readonly", (o) => { const r = o.get(k); return () => r.result as unknown; }),
    all: (s) => run(s, "readonly", (o) => { const r = o.getAll(); return () => r.result as unknown[]; }),
    put: (s, k, v) => run(s, "readwrite", (o) => { o.put(v, k); return () => {}; }),
    add: (s, k, v) =>
      run(s, "readwrite", (o) => {
        let kept: unknown = v;
        const r = o.get(k);
        r.onsuccess = () => {
          if (r.result === undefined) o.put(v, k);
          else kept = r.result;
        };
        return () => kept;
      }),
    delete: (s, k) => run(s, "readwrite", (o) => { o.delete(k); return () => {}; }),
  };
}
