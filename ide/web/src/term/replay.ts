// A terminal's stream starts with earlier output, which may arrive in many
// frames. xterm answers the queries in it, and those answers are old: input is
// held back until all of it has been written.
interface ReplayGate {
  readonly replaying: boolean;
  /** Told of each chunk once xterm has written it. */
  written(bytes: number): void;
}

/**
 * Calls again when the host resets a terminal's stream, as it does to a reader
 * that fell too far behind the output, unless stopped says the terminal is
 * gone. A stream the host ends because the process ended is left ended. A
 * stream lost with its connection is reset too; the terminal is then disposed
 * on the reconnect, which stopped reports, or the attach fails.
 */
export function reattachOnReset(stream: { readonly done: Promise<void> }, stopped: () => boolean, again: () => void): void {
  stream.done.then(
    () => {},
    () => {
      if (!stopped()) again();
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
