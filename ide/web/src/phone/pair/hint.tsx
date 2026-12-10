// Safari deletes what a page stored after a week unused unless the
// page is on the Home Screen, and the pairing keys are stored.
export const homeScreenText = "On iPhone, add this page to the Home Screen first. Otherwise Safari deletes its keys after 7 days without a visit.";

/** Shown on narrow screens only. */
export function HomeScreenHint() {
  return <p class="muted phone-only">{homeScreenText}</p>;
}
