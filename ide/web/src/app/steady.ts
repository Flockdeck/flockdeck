// A clock for how long something took or waited, which a clock set back does
// not stop. Measured by Date.now(), a gap since a moment before the clock was
// put back an hour came out an hour short: the git status read waited that
// hour, and the menu a long press opened kept the next ones away as long.
// It is still Date.now() underneath, so a test's mocked timers move it.

let last = Date.now();
let back = 0;

/** Milliseconds that only go forward: Date.now(), less the times it went back. */
export function steady(): number {
  const now = Date.now() + back;
  if (now < last) {
    back += last - now;
    return last;
  }
  return (last = now);
}
