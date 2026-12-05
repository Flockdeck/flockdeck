// x-p-pair: Safari deletes what a page stored after a week unused unless the
// page is on the Home Screen, and the pairing keys are stored.
export const homeScreenText = "On iPhone, add this page to the Home Screen first, or Safari may delete the keys after 7 days unused.";

/** Shown on narrow screens only. */
export function HomeScreenHint() {
  return <p class="muted phone-only">{homeScreenText}</p>;
}
