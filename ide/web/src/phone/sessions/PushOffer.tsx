// On the sessions list, until it is answered: the offer to notify this phone
// when a session needs an answer, which is what the phone is for.
import { useState } from "preact/hooks";
import { useAction } from "../../app/action.ts";
import { useApp } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { Button, ErrorText } from "../../controls/index.ts";
import { needsHomeScreen, noPushText, pushBrowser, pushHere, pushPlace, type PushBrowser, type PushPlace } from "../../notify/push.ts";
import { pushOn } from "../../notify/usePush.ts";
import { putOffOffer } from "./offer.ts";

export const laterText = "You can turn it on later in More, under Settings.";
export const onText = "This phone now gets a notification when a session needs you.";

/** browser: this browser's push, if it has any; place: where the page runs. Both are read from the page unless given. */
export function PushOffer(p: { machine: string; browser?: PushBrowser | undefined; place?: PushPlace }) {
  const app = useApp();
  const browser = "browser" in p ? p.browser : pushBrowser();
  const place = p.place ?? pushPlace();
  const loaded = useLoad(() => app.transport.call("push.status", {}), []);
  const turning = useAction();
  const [gone, setGone] = useState(false);
  // A host without push answers with an error, and there is nothing to offer.
  const status = loaded.error ? undefined : loaded.value;
  if (gone || !status?.self || !status.key || status.devices.some((d) => d.id === status.self)) return null;
  // A browser that cannot push at all has nothing to offer either.
  if (!browser && !needsHomeScreen(place)) return null;
  const later = () => {
    putOffOffer(app.storage, p.machine);
    setGone(true);
    app.say(laterText);
  };
  const turnOn = (browser: PushBrowser) =>
    void turning.run(async () => {
      await pushHere(browser, pushOn(app), status.key, p.machine, app.storage);
      setGone(true);
      app.say(onText);
    });
  return (
    <section class="phone-page phone-offer" aria-label="Notifications">
      <b>Know when Claude needs you</b>
      <p class="muted">{browser ? "Get a notification on this phone when a session asks for an answer, even with this page closed." : noPushText(place)}</p>
      {turning.error && <ErrorText as="p">{turning.error}</ErrorText>}
      <div class="phone-actions">
        {browser && (
          <Button variant="primary" busyLabel={turning.busy ? "Turning on..." : undefined} onClick={() => turnOn(browser)}>
            Turn on notifications
          </Button>
        )}
        <Button onClick={later}>Not now</Button>
      </div>
    </section>
  );
}
