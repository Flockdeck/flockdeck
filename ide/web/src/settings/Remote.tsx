// Remote access and the account. The host shows status; the account, sign-on
// and join code pages are the relay's own and open in a new tab. Billing opens
// from a link the host asks the relay for, in the system browser at this
// computer. The join code row is in the Remote
// section.
import { Fragment } from "preact";
import { useEffect, useState } from "preact/hooks";
import type { RemoteState } from "../../../proto/ts/proto.ts";
import { Banner, Button, Input, Placeholder, Select, Switch, ErrorText } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { sentence } from "../app/text.ts";
import { Devices } from "../devices/Devices.tsx";
import { RemoteConfirm } from "./RemoteConfirm.tsx";
import { Row } from "./Row.tsx";
import { accountPage, accountRows, billingElsewhere, importedNotice, joinCode, openBilling } from "./model.ts";

/** A button for one of the relay's own pages, where there is one. */
function Page({ state, label }: { state: RemoteState; label: string }) {
  const href = accountPage(state);
  return href ? (
    <a class="btn btn-small" href={href} target="_blank" rel="noreferrer">
      {label}
    </a>
  ) : null;
}

/** The Plan row and its Billing button, with what went wrong under it. */
function Plan({ state, plan }: { state: RemoteState; plan: string }) {
  const app = useApp();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [note, setNote] = useState<string>();
  const open = () => {
    setBusy(true);
    setFailed(undefined);
    setNote(undefined);
    const browser = {
      tab: () => window.open("", "_blank"),
      page: (url: string) => void window.open(url, "_blank", "noopener,noreferrer"),
    };
    openBilling(app.transport, state.local, browser, accountPage(state))
      .then(setNote, (e: Error) => setFailed(sentence(e.message)))
      .finally(() => setBusy(false));
  };
  return (
    <>
      <Row label="Plan">
        <span>{plan}</span>
        <Button small disabled={app.readOnly} busyLabel={busy ? "Opening..." : undefined} onClick={open}>
          Billing
        </Button>
      </Row>
      {failed && <ErrorText as="p">{failed}</ErrorText>}
      {note && (
        <p class="muted" role="status">
          {note} {note === billingElsewhere && <Page state={state} label="Open the relay's page" />}
        </p>
      )}
    </>
  );
}

export function Remote() {
  const app = useApp();
  const [state, setState] = useState<RemoteState>();
  const [failed, setFailed] = useState<string>();
  const [relay, setRelay] = useState("");
  const [join, setJoin] = useState("");
  const [invite, setInvite] = useState("");
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState<"off" | "relay">();
  const [pairing, setPairing] = useState(false);

  const take = (s: RemoteState) => {
    setState(s);
    setRelay(s.relay);
    setFailed(undefined);
  };
  const run = (what: () => Promise<RemoteState>) => {
    setBusy(true);
    what()
      .then(take, (e: Error) => setFailed(e.message))
      .finally(() => setBusy(false));
  };
  const load = () => run(() => app.transport.call("remote.get", {}));
  useEffect(load, []);
  // While the relay waits for an email to be verified, look again until it is.
  const verifying = !!state?.verify;
  useEffect(() => {
    if (!verifying) return;
    const t = setInterval(() => app.transport.call("remote.get", {}).then(take, () => {}), 2000);
    return () => clearInterval(t);
  }, [verifying]);

  if (!state) {
    return failed ? (
      <>
        <ErrorText as="p">{failed}</ErrorText>
        <Button onClick={load}>Retry</Button>
      </>
    ) : (
      <Placeholder>Loading...</Placeholder>
    );
  }
  const readOnly = app.readOnly || busy;
  // A code is sent only when turning on; the host uses it if it has to register.
  const set = (enabled: boolean, to?: string) =>
    run(() => app.transport.call("remote.set", { enabled, relay: to, ...(enabled ? { join: join.trim() || undefined, invite: invite.trim() || undefined } : {}) }));
  const account = state.account;
  const code = joinCode(state);
  return (
    <div class="settings-rows">
      {failed && <Banner tone="error" title={failed} />}
      <h3>Remote</h3>
      <Switch
        label="Remote access"
        checked={state.enabled}
        saving={busy}
        disabled={app.readOnly || (!state.enabled && !state.local)}
        onChange={(on) => (on ? set(true) : setAsking("off"))}
      />
      <p class="muted" aria-live="polite">
        {state.verify
          ? "Waiting for your email to be verified."
          : !state.enabled
          ? `Off: no device can reach ${app.machine} ${state.local ? "from outside" : "until someone turns it on there"}.`
          : state.connected
            ? "Connected to the relay."
            : state.error
              ? `Not connected. ${sentence(state.error)}`
              : "Not connected to the relay."}
      </p>
      {!state.enabled && !state.verify && state.error && <ErrorText as="p">{sentence(state.error)}</ErrorText>}
      {state.imported && <p class="muted">{importedNotice}</p>}
      {state.verify && (
        <div class="settings-rows">
          <p>This relay makes an account only for a verified email address.</p>
          <ol>
            <li>
              Open{" "}
              <a href={state.verify.url} target="_blank" rel="noreferrer">
                the relay's page
              </a>{" "}
              and enter your email address.
            </li>
            <li>Open the link the relay emails you.</li>
            <li>
              Enter this confirmation code on the page that opens: <code class="verify-code">{state.verify.matchCode}</code>
            </li>
          </ol>
          <p class="muted verify-url">Or copy this address: {state.verify.url}</p>
          <p class="muted">The link expires at {new Date(state.verify.expires).toLocaleTimeString()}. Your email address goes to the relay, not to {app.machine}.</p>
          <div class="settings-actions">
            <Button disabledReason={state.local ? undefined : `Only ${app.machine} itself can cancel`} onClick={() => set(false)}>
              Cancel
            </Button>
          </div>
        </div>
      )}
      <Input label="Relay" value={relay} onInput={setRelay} disabled={readOnly || !state.local} />
      <p class="muted">{state.local ? "If you change it, every device has to pair again." : `Only ${app.machine} itself can change it.`}</p>
      {state.local && relay.trim() !== state.relay && (
        <div class="settings-actions">
          <Button onClick={() => setAsking("relay")}>Change relay</Button>
          <Button variant="link" onClick={() => setRelay(state.relay)}>
            Keep {state.relay}
          </Button>
        </div>
      )}
      <Row label="Join code for another computer" help="Adds another computer to this account. Made on the relay's page.">
        {code.create ? (
          <a class="btn btn-small" href={code.create} target="_blank" rel="noreferrer">
            Create code
          </a>
        ) : (
          <Button small disabledReason={code.createReason}>
            Create code
          </Button>
        )}
      </Row>
      {code.enter && (
        <>
          <Input label="Join code from another computer (optional)" value={join} onInput={setJoin} disabled={readOnly} />
          <Input label="Invite (optional)" value={invite} onInput={setInvite} disabled={readOnly} />
          <p class="muted">Used only when you turn remote access on and this computer has no account. A join code adds it to the same account.</p>
        </>
      )}
      <Row label="Pair a device">
        <Button disabledReason={state.enabled ? undefined : "Turn remote access on first"} onClick={() => setPairing(true)}>
          Pair
        </Button>
      </Row>

      <h3>Account</h3>
      {state.accountError && (
        <>
          <ErrorText as="p">{sentence(state.accountError)}</ErrorText>
          <Button onClick={load}>Retry</Button>
        </>
      )}
      {!account && !state.accountError && <p class="muted">Turn remote access on to register with the relay.</p>}
      {account && (
        <>
          {accountRows(state).map(([k, v]) => (
            <Fragment key={k}>
              {/* The switch goes above single sign-on. */}
              {k === "Single sign-on" && account.emailPairing && (
                <Select
                  label="Pair by email"
                  value={account.emailPairing}
                  disabled={readOnly}
                  options={[
                    { value: "off", label: "Off" },
                    ...(state.local || account.emailPairing !== "off"
                      ? [
                          { value: "link+code", label: "A link and a code" },
                          { value: "link", label: "A link" },
                        ]
                      : []),
                  ]}
                  onInput={(mode) => run(() => app.transport.call("remote.emailPairing", { mode }))}
                />
              )}
              {k === "Plan" ? (
                <Plan state={state} plan={v} />
              ) : (
                <Row label={k}>
                  <span>{v}</span>
                  {k === "Account" && <Page state={state} label={v ? "Manage account" : "Sign in"} />}
                </Row>
              )}
            </Fragment>
          ))}
          <Row label="Invite by email" help="Sent from the relay's page.">
            <Page state={state} label="Send invite" />
          </Row>
          <p class="muted">Billing opens from this app. The account, sign-in and email invite pages belong to the relay, and need a browser that is paired with it.</p>
        </>
      )}

      {asking === "off" && (
        <RemoteConfirm title="Turn remote access off?" action="Turn off" variant="primary-danger" onConfirm={() => (setAsking(undefined), set(false))} onCancel={() => setAsking(undefined)}>
          <p>All remote devices disconnect.</p>
          {!state.local && <p>You are on one of them, so you will lose this connection. Only someone at {app.machine} can turn it on again.</p>}
        </RemoteConfirm>
      )}
      {asking === "relay" && (
        <RemoteConfirm title="Change relay?" action="Change relay" variant="primary" onConfirm={() => (setAsking(undefined), set(true, relay.trim()))} onCancel={() => setAsking(undefined)}>
          <p>Every device has to pair again.</p>
        </RemoteConfirm>
      )}
      {pairing && <Devices onClose={() => setPairing(false)} />}
    </div>
  );
}
