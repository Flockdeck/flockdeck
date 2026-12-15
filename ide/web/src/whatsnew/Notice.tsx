// What's new: the quiet notice after an update. Apart from the notes, whose
// code loads when they open.
import { useApp, useAppPick } from "../app/ctx.ts";
import { Button } from "../controls/Button.tsx";
import { focusNearWhenGone } from "../controls/opener.ts";
import "./whatsnew.css";

/** Offered once after an update; Read opens the notes, Dismiss puts it away. */
export function WhatsNewNotice(p: { onRead?: () => void }) {
  const app = useApp();
  const { whatsNew } = useAppPick("whatsNew");
  if (!whatsNew?.offered) return null;
  return (
    <div class="toast whatsnew-notice" role="status">
      <b>Flockdeck is updated to {whatsNew.version}</b>
      <div class="actions">
        <Button small variant="primary" onClick={() => (p.onRead ? (app.dismissWhatsNew(), p.onRead()) : app.showWhatsNew())}>
          Read
        </Button>
        <Button small onClick={() => (focusNearWhenGone(document.activeElement?.closest(".whatsnew-notice")), app.dismissWhatsNew())}>
          Dismiss
        </Button>
      </div>
    </div>
  );
}
