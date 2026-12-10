// A terminal's stream starts with earlier output, which may arrive in many
// frames. xterm answers the queries in it, and those answers are old: input is
// held back until all of it has been written.
interface ReplayGate {
  readonly replaying: boolean;
  /** Told of each chunk once xterm has written it. */
  written(bytes: number): void;
}

/**
 * Watches how a terminal's stream ends, unless stopped says the terminal is
 * gone. The host ends it when the process has ended and its output is all
 * sent. It resets it to drop a reader that fell too far behind the output,
 * which is attached again. A stream lost with its connection is reset too; the
 * terminal is then disposed on the reconnect, which stopped reports, or the
 * attach fails.
 */
export function watchStreamEnd(
  stream: { readonly done: Promise<void> },
  stopped: () => boolean,
  on: { ended(): void; reset(): void },
): void {
  stream.done.then(
    () => {
      if (!stopped()) on.ended();
    },
    () => {
      if (!stopped()) on.reset();
    },
  );
}

export function replayGate(length: number): ReplayGate {
  let left = length;
  return {
    get replaying() {
      return left > 0;
    },
    written(bytes) {
      left -= bytes;
    },
  };
}
