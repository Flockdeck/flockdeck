import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { Button, Dialog, Status, Switch } from "../controls/index.ts";
import { PushDevices } from "./PushDevices.tsx";
import { blockedText } from "./push.ts";
import { notifyByDefault } from "./notify.ts";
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
      <Switch label="Notice in this window when a session is waiting" byDefault={notifyByDefault.inApp} checked={notify.inApp} onChange={(inApp) => app.setNotify({ inApp })} />
      <Switch label="Also when a session finishes its turn" byDefault={notifyByDefault.finished} checked={notify.finished} onChange={(finished) => app.setNotify({ finished })} />
      <Switch label="When a helper finishes, with Review for its branch" byDefault={notifyByDefault.helpers} checked={notify.helpers} onChange={(helpers) => app.setNotify({ helpers })} />
      {inPage && (
        <>
          <Switch label={byApp ? "System notification" : "Browser notification"} checked={on} disabled={permission === "denied" || permission === "unsupported"} onChange={(v) => void browser(v)} />
          {permission === "denied" && <p class="muted">{blockedText}</p>}
          {permission === "unsupported" && <p class="muted">{cannot}</p>}
          <Switch
            label="Show session names in notifications"
            byDefault={notifyByDefault.names}
            checked={notify.names}
            onChange={(names) => app.setNotify({ names })}
            hint={`Such as "Docs is waiting". Off, a notification says only that something needs you, as one on a locked screen should. Pushes to phones always say only that.`}
          />
          {on && <Button onClick={() => setSaid(app.notifier.show() ? "Sent." : cannot)}>Send test</Button>}
          <Status text={said} />
          <p class="muted">
            {byApp
              ? "Clicking a notification opens the session. It shows while the window is not in front, and with the window closed."
              : "A notification reaches this browser only while Flockdeck is open in it."}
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
  const { notices } = useAppPick("notices");
  const ids = useSelect(app.store, (st) => (st.sessions ?? []).map((s) => s.id));
  return (
    <section class="recent-notices" aria-label="Recent notices">
      <h3>Recent</h3>
      {notices.length === 0 ? (
        <p class="muted">No notices yet. Those this window shows are listed here.</p>
      ) : (
        <ul class="recent-notices-list">
          {notices.map((n, i) => {
            const there = n.sessionId && ids.includes(n.sessionId);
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
