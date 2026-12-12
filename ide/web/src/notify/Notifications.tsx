import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Button, Dialog, Switch } from "../controls/index.ts";
import { PushDevices } from "./PushDevices.tsx";
import { clock } from "../app/time.ts";

const cannot = "This browser cannot show notifications from this page.";

export function NotificationSettings() {
  const app = useApp();
  const { notify, width } = useAppPick("notify", "width");
  // Phone browsers notify only through a service worker, which is push.
  const inPage = width !== "phone";
  const [permission, setPermission] = useState(() => app.notifier.permission());
  const [said, setSaid] = useState<string>();

  const browser = async (on: boolean) => {
    setSaid(undefined);
    if (on) {
      const p = await app.notifier.ask();
      setPermission(p);
      if (p !== "granted") return app.setNotify({ browser: false });
    }
    app.setNotify({ browser: on });
  };
  const on = notify.browser && permission === "granted";
  const byApp = app.notifier.byApp === true;

  return (
    <>
      <Switch label="Notice in this window when a session is waiting" checked={notify.inApp} onChange={(inApp) => app.setNotify({ inApp })} />
      <Switch label="Also when a session finishes its turn" checked={notify.finished} onChange={(finished) => app.setNotify({ finished })} />
      <Switch label="When a helper finishes, with Review for its branch" checked={notify.helpers} onChange={(helpers) => app.setNotify({ helpers })} />
      {inPage && (
        <>
          <Switch label={byApp ? "System notification" : "Browser notification"} checked={on} disabled={permission === "denied" || permission === "unsupported"} onChange={(v) => void browser(v)} />
          {permission === "denied" && <p class="muted">Notifications are blocked. Allow them in your browser settings.</p>}
          {permission === "unsupported" && <p class="muted">{cannot}</p>}
          {on && <Button onClick={() => setSaid(app.notifier.show() ? "Sent." : cannot)}>Send test</Button>}
          {said && <p role="status">{said}</p>}
          <p class="muted">
            {byApp
              ? "A notification says only that something needs you. Clicking it opens the session. It shows while the window is not in front, and with the window closed."
              : "A notification says only that something needs you. It reaches this browser only while Flockdeck is open in it."}
          </p>
        </>
      )}
      <PushDevices />
    </>
  );
}

/** The notices this window has shown, newest first. One about a session opens it. */
export function RecentNotices({ onOpen = () => {} }: { onOpen?: () => void }) {
  const app = useApp();
  const { notices, sessions = [] } = useAppPick("notices", "sessions");
  return (
    <section class="recent-notices" aria-label="Recent notices">
      <h3>Recent</h3>
      {notices.length === 0 ? (
        <p class="muted">No notices yet. Those this window shows are listed here.</p>
      ) : (
        <ul class="recent-notices-list">
          {notices.map((n, i) => {
            const there = n.sessionId && sessions.some((s) => s.id === n.sessionId);
            return (
              <li key={i}>
                <span class="muted">{clock(n.at)}</span>{" "}
                {there ? (
                  <Button small variant="link" onClick={() => (onOpen(), app.showSession(n.sessionId!))}>
                    {n.text}
                  </Button>
                ) : (
                  <span>{n.text}</span>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

export function NotificationsDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog title="Notifications" onCancel={onClose} actions={<Button onClick={onClose}>Close</Button>}>
      <RecentNotices onOpen={onClose} />
      <h3>Settings</h3>
      <NotificationSettings />
    </Dialog>
  );
}

export function NotificationsButton() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" class="status-item" onClick={() => setOpen(true)}>
        Notifications
      </button>
      {open && <NotificationsDialog onClose={() => setOpen(false)} />}
    </>
  );
}
