// Holds back the answer to the next call of a method, as a patched answer
// that is checked first or a streamed one is, so that a later call's answer
// comes before it.
import type { Transport } from "../src/net/transport.ts";

/** Holds the answer to the next call of method on transport until the returned release is called. */
export function holdNext(transport: Transport, method: string): () => void {
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  let first = true;
  const call = transport.call.bind(transport);
  (transport as { call: typeof call }).call = ((m: string, params: unknown) => {
    const answer = call(m as never, params as never);
    if (m !== method || !first) return answer;
    first = false;
    return answer.then(
      async (r) => (await held, r),
      async (e: unknown) => {
        await held;
        throw e;
      },
    );
  }) as typeof call;
  return release;
}
