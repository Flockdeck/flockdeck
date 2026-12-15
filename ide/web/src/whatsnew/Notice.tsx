// What's new: the quiet notice after an update. Its code loads when it is
// offered, not with the first paint, and the notes' code when they open.
import { useAppPick } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";

const Offer = lazy(() => import("./Offer.tsx").then((m) => m.WhatsNewOffer), "");

/** Offered once after an update; Read opens the notes, Dismiss puts it away. */
export function WhatsNewNotice(p: { onRead?: () => void }) {
  const { whatsNew } = useAppPick("whatsNew");
  return whatsNew?.offered ? <Offer version={whatsNew.version} onRead={p.onRead} /> : null;
}
