// A terminal's stream starts with earlier output, which may arrive in many
// frames. xterm answers the queries in it, and those answers are old: input is
// held back until all of it has been written.
export interface ReplayGate {
  readonly replaying: boolean;
  /** Told of each chunk once xterm has written it. */
  written(bytes: number): void;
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
