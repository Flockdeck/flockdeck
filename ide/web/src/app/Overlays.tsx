// Dialogs, the notification and the disconnected dialog.
import { Fragment } from "preact";
import { bindingOf, changedOn, comboLabel, editorKeyList, editorKeyOf, shortcutList, type Bindings } from "../settings/model.ts";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { useNewAddress } from "./newAddress.tsx";
import { Button, Checkbox, Dialog, Input, ErrorText, Status } from "../controls/index.ts";
import { useAction } from "./action.ts";
import { BreakpointDialog } from "../debug/BreakpointDialog.tsx";
import { diffKeys } from "../review/keys.ts";
import { debugSteps } from "../debug/debug.ts";
import { copy } from "./bits.tsx";
import { isMac, useApp, useAppPick } from "./ctx.ts";
import type { DialogSpec } from "./controller.ts";
import { useStore } from "./store.ts";
import { baseOf } from "../files/ops.ts";
import { useUnsaved } from "../files/held.ts";
import { inDesktopWindow, lostText, retryHelps } from "../devices/model.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { NotificationsDialog } from "../notify/Notifications.tsx";
import { plural, visible } from "./text.ts";
import { BranchesDialog, NewFromTemplateDialog, NewScratchDialog, NewTagDialog, PullChoiceDialog, PushDialog, RebaseDialog, ResetDialog } from "./views.ts";
import { EditsPreview } from "../editor/lsp/Preview.tsx";
import { OwnerButton } from "./owner.tsx";

function Confirm({ d, close }: { d: Extract<DialogSpec, { kind: "confirm" }>; close: () => void }) {
  const action = useAction();
  const { busy, error, setError } = action;
  const [checked, setChecked] = useState(!!d.check?.on);
  // One confirmation may replace another in the same place.
  useEffect(() => (setError(undefined), setChecked(!!d.check?.on)), [d]);
  const run = (act: (checked?: boolean) => Promise<void> = d.run) =>
    action.run(async () => {
      await act(d.check ? checked : undefined);
      close();
    });
  return (
    <Dialog
      title={d.title}
      onCancel={close}
      actions={
        <>
          <Button variant={d.danger ? "primary-danger" : "primary"} busyLabel={busy ? d.busy : undefined} onClick={() => void run()}>
            {d.action}
          </Button>
          {d.other && (
            <Button variant="danger" disabledReason={busy ? d.busy : undefined} onClick={() => void run(d.other!.run)}>
              {d.other.action}
            </Button>
          )}
          <Button initialFocus onClick={close}>
            Cancel
          </Button>
        </>
      }
    >
      {d.text && <div class="confirm-text">{d.text}</div>}
      {d.code !== undefined && <pre class="confirm-code">{d.code}</pre>}
      {d.facts && (
        <dl class="confirm-facts">
          {d.facts.map(([name, value]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      )}
      {d.note && <div class="confirm-text muted">{d.note}</div>}
      {d.check && <Checkbox label={d.check.label} checked={checked} onChange={setChecked} />}
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </Dialog>
  );
}

function Rename({ d, close }: { d: Extract<DialogSpec, { kind: "rename" }>; close: () => void }) {
  const [name, setName] = useState(d.value);
  const action = useAction();
  const error = action.error;
  const run = async () => {
    if (!name.trim()) return;
    await action.run(async () => {
      await d.run(name.trim());
      close();
    });
  };
  return (
    <Dialog
      title={d.title}
      onCancel={close}
      actions={
        <>
          <Button variant="primary" disabledReason={name.trim() ? undefined : "Enter a name"} onClick={() => void run()}>
            {d.action ?? "Rename"}
          </Button>
          <Button onClick={close}>Cancel</Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), void run())}>
        <Input label={d.label ?? "Name"} value={name} onInput={setName} error={error} />
      </form>
    </Dialog>
  );
}

/** Also shown before switching away from a project. */
function Unsaved({ d, close }: { d: Extract<DialogSpec, { kind: "unsaved" }>; close: () => void }) {
  const app = useApp();
  useAppPick("conn");
  const all = useStore(app.buffers.store).all;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const names = d.keys.map((k) => visible(baseOf(all[k]?.ref.path ?? ""))).join(", ");
  const done = () => {
    close();
    d.then();
  };
  const save = async () => {
    setBusy(true);
    for (const key of d.keys) {
      if (!(await app.save(key))) {
        const b = app.buffers.get(key);
        setError(b?.disk ? `${visible(b.ref.path)} changed on disk. Open it and choose which version to keep.` : (b?.saveError ?? "Not saved"));
        setBusy(false);
        return;
      }
    }
    done();
  };
  return (
    <Dialog
      title={d.keys.length === 1 ? `Save ${names}?` : `Save ${d.keys.length} files?`}
      onCancel={close}
      actions={
        <>
          <OwnerButton
            variant="primary"
            busyLabel={busy ? "Saving..." : undefined}
            onClick={() => void save()}
          >
            Save
          </OwnerButton>
          <Button variant="danger" onClick={done}>
            Don't save
          </Button>
          <Button initialFocus onClick={close}>
            Cancel
          </Button>
        </>
      }
    >
      <div>Your changes to {names} are not saved.</div>
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </Dialog>
  );
}

const shortcuts = (changed: Bindings, mac: boolean): [string, string][] => [
  ["Shift twice", "Files, sessions and actions"],
  ...shortcutList.map((x): [string, string] => [comboLabel(bindingOf(x.id, changed, mac), mac), x.label]),
  [mac ? "Cmd+Enter" : "Ctrl+Enter", "Commit from the message field, start from New session, or merge from Confirm merge"],
  ["Alt+click", "Add a caret, in the editor"],
  ["Alt+Shift+drag", "Select a column, in the editor"],
  ...editorKeyList.map((k): [string, string] => [comboLabel(editorKeyOf(k, mac), mac), `${k.label}, in the editor`]),
  ["F6 / Shift+F6", "Next or previous part of the window"],
  ...(mac ? [] : ([["Ctrl+Shift+C / Ctrl+Shift+V", "Copy or paste, in a terminal"]] as [string, string][])),
  [mac ? "Cmd+wheel" : "Ctrl+wheel", "Bigger or smaller text, in a terminal"],
  ...diffKeys(mac),
  ...debugSteps.map((s): [string, string] => [s.key, `${s.text}, while the debugger is paused`]),
];

export function Dialogs() {
  const app = useApp();
  const { dialog: d, settings } = useAppPick("dialog", "settings");
  if (!d) return null;
  const close = () => app.closeDialog(d);
  if (d.kind === "confirm") return <Confirm d={d} close={close} />;
  if (d.kind === "rename") return <Rename d={d} close={close} />;
  if (d.kind === "unsaved") return <Unsaved d={d} close={close} />;
  if (d.kind === "branches") return <BranchesDialog close={close} />;
  if (d.kind === "push") return <PushDialog close={close} />;
  if (d.kind === "pullChoice") return <PullChoiceDialog text={d.text} close={close} />;
  if (d.kind === "newTag") return <NewTagDialog spec={d} close={close} />;
  if (d.kind === "newFromTemplate") return <NewFromTemplateDialog spec={d} close={close} />;
  if (d.kind === "rebase") return <RebaseDialog spec={d} close={close} />;
  if (d.kind === "reset") return <ResetDialog spec={d} close={close} />;
  if (d.kind === "edits") return <EditsPreview d={d} close={close} />;
  if (d.kind === "breakpoint") return <BreakpointDialog d={d} close={close} />;
  if (d.kind === "newScratch") return <NewScratchDialog close={close} />;
  return (
    <Dialog title="Keyboard shortcuts" onCancel={close} actions={<Button onClick={close}>Close</Button>}>
      <Button variant="link" onClick={() => (close(), void app.signIn())}>
        Sign in to Claude
      </Button>
      <Button variant="link" onClick={() => (close(), app.openSettings("help"))}>
        Help and logs
      </Button>
      <dl class="facts">
        {shortcuts(changedOn(settings), isMac()).map(([k, v]) => (
          <Fragment key={k + v}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </Fragment>
        ))}
      </dl>
    </Dialog>
  );
}

export function Disconnected() {
  const app = useApp();
  const { conn, everConnected, quit } = useAppPick("conn", "everConnected", "quit");
  const remote = useContext(RemoteContext);
  const dirty = useUnsaved().length;
  const [copied, setCopied] = useState<boolean>();
  const { connect, field } = useNewAddress(app);
  // A restarted host refuses the old token.
  const refused = useRef(false);
  if (conn.status === "unauthorized") refused.current = true;
  else if (conn.status === "connected") refused.current = false;
  // Stays up while a reconnect attempt is in flight.
  if (!everConnected || conn.status === "connected" || conn.status === "outdated") return null;
  return (
    <Dialog
      title={`Lost connection to ${app.machine}`}
      onCancel={() => {}}
      actions={
        <>
          {(refused.current || retryHelps(remote?.trouble)) && (
            <Button
              variant="primary"
              busyLabel={conn.status === "connecting" ? "Retrying..." : undefined}
              onClick={refused.current ? connect : () => app.transport.retryNow()}
            >
              {refused.current ? "Connect" : "Retry"}
            </Button>
          )}
          {dirty > 0 && <Button onClick={() => void copy(app.buffers.unsavedText()).then(setCopied)}>Copy unsaved text</Button>}
          {remote?.trouble === "version" && <Button onClick={() => location.reload()}>Reload</Button>}
          {remote?.trouble === "refused" && (
            <Button variant="danger" onClick={() => remote.forget()}>
              Forget this machine
            </Button>
          )}
          {remote && <Button onClick={() => remote.leave()}>Choose another machine</Button>}
        </>
      }
    >
      {refused.current ? (
        <form onSubmit={(e) => (e.preventDefault(), connect())}>
          <p>Flockdeck was restarted on that machine, so this window's access token no longer works. Paste the new address it printed, or run flockdeck there with no command to open a new window.</p>
          {field}
        </form>
      ) : (
        <div>{lostText(app.machine, remote?.trouble, "attempt" in conn ? conn.attempt : undefined, quit, inDesktopWindow())}</div>
      )}
      {dirty > 0 && (
        <div>
          <b>
            This window holds unsaved changes in {plural(dirty, "file")}. Don't close it.
          </b>
        </div>
      )}
      <Status as="div" text={copied === undefined ? undefined : copied ? "Copied." : "The browser did not allow copying."} />
    </Dialog>
  );
}

// How long a notice stays up, in milliseconds.
const toastTime = 8000;

/** onOpen replaces how a toast's session is opened. */
export function Toast({ onOpen, onReview }: { onOpen?: (sessionId: string) => void; onReview?: (sessionId: string) => void } = {}) {
  const app = useApp();
  const [settings, setSettings] = useState(false);
  const { toast } = useAppPick("toast");
  // The notice the pointer or focus is on. A notice that goes while held
  // fires no leave or blur, so the hold is kept with the notice it was for.
  const [heldFor, setHeldFor] = useState<typeof toast>();
  const held = toast !== undefined && heldFor === toast;
  const setHeld = (on: boolean) => setHeldFor(on ? toast : undefined);
  const close = () => {
    setHeld(false);
    app.store.set({ toast: undefined });
  };
  // A notice with an action, such as Undo, stays until it is dismissed, so
  // there is time to reach it from the keyboard (F6) or a screen reader.
  useEffect(() => {
    if (!toast || held || toast.action) return;
    const t = setTimeout(close, toastTime);
    return () => clearTimeout(t);
  }, [toast, held]);
  return (
    <div class="toast-area">
      {/* Only the words are read out, from a region that is always there. */}
      <p class="sr" aria-live="polite">
        {toast ? `${toast.title}. ${toast.text}` : ""}
      </p>
      {settings && <NotificationsDialog onClose={() => setSettings(false)} />}
      {toast && (
        <div
          class="toast"
          role="group"
          aria-label="Notice"
          onPointerEnter={() => setHeld(true)}
          onPointerLeave={() => setHeld(false)}
          onFocusCapture={() => setHeld(true)}
          onBlurCapture={() => setHeld(false)}
        >
          <div class="toast-head">
            <b>{toast.title}</b>
            <button type="button" class="icon-btn" aria-label="Dismiss" onClick={close}>
              ×
            </button>
          </div>
          <div>{toast.text}</div>
          <Button variant="link" onClick={() => (setSettings(true), close())}>
            Notification settings
          </Button>
          {toast.sessionId && (
            <Button small onClick={() => (onOpen ? (onOpen(toast.sessionId!), close()) : app.openSession(toast.sessionId!))}>
              Open
            </Button>
          )}
          {toast.review && toast.sessionId && (
            <Button small onClick={() => ((onReview ?? ((id) => app.reviewSession(id)))(toast.sessionId!), close())}>
              Review
            </Button>
          )}
          {toast.action && (
            <Button small onClick={() => (toast.action!.run(), close())}>
              {toast.action.label}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
