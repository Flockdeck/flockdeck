// The host's large answers, kept by method and params with their digests. A
// request names the digest of the answer kept for it, and the host answers
// "same" instead of sending it again, or a patch to it (ide/proto/doc.go). They outlive a
// connection, so a reconnect that reads everything again costs little.

/** An answer kept: its digest, and the response's JSON, read again when used. */
export interface Kept {
  digest: string;
  text: string;
}

export class Answers {
  #all = new Map<string, Kept>();
  #size = 0;
  readonly #max: number;

  /** max bounds the characters kept; the answers used longest ago go first. */
  constructor(max = 6 << 20) {
    this.#max = max;
  }

  get(key: string): Kept | undefined {
    const kept = this.#all.get(key);
    if (!kept) return undefined;
    // Used now, so last to go.
    this.#all.delete(key);
    this.#all.set(key, kept);
    return kept;
  }

  put(key: string, kept: Kept): void {
    this.#drop(key);
    if (kept.text.length > this.#max) return;
    this.#all.set(key, kept);
    this.#size += kept.text.length;
    for (const [k] of this.#all) {
      if (this.#size <= this.#max) break;
      this.#drop(k);
    }
  }

  /** Forgets the answer kept for key, as when a patch to it did not fit. */
  delete(key: string): void {
    this.#drop(key);
  }

  get size(): number {
    return this.#size;
  }

  #drop(key: string): void {
    const was = this.#all.get(key);
    if (!was) return;
    this.#all.delete(key);
    this.#size -= was.text.length;
  }
}
