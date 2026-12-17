// Safari deletes what a page stored after a week unused unless the page is
// on the Home Screen, and the pairing keys are stored. A page opened from the
// Home Screen keeps its own, so the keys are made there.
import { needsHomeScreen, pushPlace, type PushPlace } from "../../notify/push.ts";

export const homeScreenText =
  "On iPhone and iPad, pair from the Home Screen. In Safari, tap Share, then Add to Home Screen, open Flockdeck from there, and use Other ways to pair. Safari deletes the keys of a page not visited for 7 days, and the Home Screen keeps its own.";

/** Said in Safari on iPhone and iPad only, and not once opened from the Home Screen. */
export function HomeScreenHint({ place = pushPlace() }: { place?: PushPlace }) {
  return needsHomeScreen(place) ? <p class="muted">{homeScreenText}</p> : null;
}
