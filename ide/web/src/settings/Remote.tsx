// Remote access and the account. The host shows status, and asks the relay for
// the account, its desktops and join codes. Billing opens from a link the host
// asks the relay for, in the system browser at this computer.
import { Loading } from "../app/bits.tsx";
import { useEffect, useState } from "preact/hooks";
import { pollWhileShown } from "../app/viewreads.ts";
import type { RemoteState } from "../../../proto/ts/proto.ts";
import { Banner, Button, Input, Switch, ErrorText, Status } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { sentence } from "../app/text.ts";
import { hostHas } from "../app/hostcaps.ts";
import { DeviceDialog, useDevices, type Asked } from "../devices/Devices.tsx";
import { DeleteAccount } from "./DeleteAccount.tsx";
import { Desktops, JoinCodeRow } from "./Desktops.tsx";
import { RemoteConfirm } from "./RemoteConfirm.tsx";
import { Row } from "./Row.tsx";
import { accountRows, billingTabs, joinCode, openBilling } from "./model.ts";

/** The Plan row and its Billing button, with what went wrong under it. */
function Plan({ state, plan }: { state: RemoteState; plan: string }) {
  const app = useApp();
  useAppPick("conn");
  const opening = useAction();
  const [note, setNote] = useState<string>();
  const open = () => {
    setNote(undefined);
    void opening.run(async () => setNote(await openBilling(app.transport, state.local, billingTabs(window))));
  };
  return (
    <>
      <Row label="Plan">
        <span>{plan}</span>
        <Button small disabled={app.readOnly} busyLabel={opening.busy ? "Opening..." : undefined} onClick={open}>
          Billing
        </Button>
      </Row>
      {opening.error && <ErrorText as="p">{sentence(opening.error)}</ErrorText>}
      <Status class="muted" text={note} />
    </>
  );
}

/**
 * With remote access on, pairing is what comes next: Pair a device shows the
 * one-time code a phone scans, and moves on to checking its safety code, as
 * under Devices.
 */
function PairHere({ origin }: { origin: string }) {
  const devs = useDevices();
  const [asked, setAsked] = useState<Asked>();
  if (!devs.owner) return null;
  return (
    <div class="settings-rows">
      <div class="actions">
        <Button variant="primary" onClick={() => setAsked({ kind: "link" })}>
          Pair a device
        </Button>
      </div>
      <p class="muted">{pairHereText(origin)}</p>
      {asked && <DeviceDialog asked={asked} devs={devs} onAsk={setAsked} />}
    </div>
  );
}

/** What the relay field says at the machine, with the default when the host names it. */
export const relayHint = (fallback: string | undefined) =>
  `The server that connects your devices to this desktop. Change it only for a relay you host yourself: every device then pairs again.${fallback ? ` The default is ${fallback}.` : ""}`;

/** What the Remote page says under Pair a device: how a phone pairs, and where the remote page is. */
export const pairHereText = (origin: string) =>
  `Shows a one-time code to scan with your phone's camera, which pairs it with this desktop.${origin ? ` Paired devices open Flockdeck at ${origin}.` : ""}`;

export function Remote() {
  const app = useApp();
  useAppPick("conn");
  const [state, setState] = useState<RemoteState>();
  const [relay, setRelay] = useState("");
  const [join, setJoin] = useState("");
  const [invite, setInvite] = useState("");
  const action = useAction();
  const failed = action.error;
  const busy = !!action.busy;
  const [asking, setAsking] = useState<"off" | "relay">();
  const [loads, setLoads] = useState(0);

  const take = (s: RemoteState) => {
    setState(s);
    setLoads((n) => n + 1);
    setRelay(s.relay);
    action.setError(undefined);
  };
  const run = (what: () => Promise<RemoteState>) => void action.run(async () => take(await what()));
  const load = () => run(() => app.transport.call("remote.get", {}));
  useEffect(load, []);
  // What changed on the relay while this page was in the background shows when it is back.
  useEffect(() => {
    const again = () => void app.transport.call("remote.get", {}).then(take, () => {});
    window.addEventListener("focus", again);
    return () => window.removeEventListener("focus", again);
  }, []);
  // While the relay waits for an email to be verified, look again until it
  // is: while this page is shown, and at once on coming back from the email.
  const verifying = !!state?.verify;
  useEffect(() => {
    if (!verifying) return;
    return pollWhileShown(document, () => void app.transport.call("remote.get", {}).then(take, () => {}), 2000);
  }, [verifying]);

  if (!state) {
    return failed ? (
      <>
        <ErrorText as="p">{failed}</ErrorText>
        <Button onClick={load}>Try again</Button>
      </>
    ) : (
      <Loading text="Loading..." />
    );
  }
  const readOnly = app.readOnly || busy;
  // An older host does not say which relay is the default.
  const fallback = hostHas(app, "defaultRelay") ? state.defaultRelay : undefined;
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
        disabledReason={app.whyReadOnly} disabled={(!state.enabled && !state.local)}
        onChange={(on) => (on ? set(true) : setAsking("off"))}
      />
      <p class="muted" aria-live="polite">
        {state.verify
          ? "Waiting for your email to be verified."
          : !state.enabled
          ? `Off: no device can reach ${app.machine} ${state.local ? "from outside. Turn it on to use Flockdeck from your phone, then choose Pair a device" : "until someone turns it on there"}.`
          : state.connected
            ? "Connected to the relay."
            : state.error
              ? `Not connected. ${sentence(state.error)}`
              : "Not connected to the relay."}
      </p>
      {!state.enabled && !state.verify && state.error && <ErrorText as="p">{sentence(state.error)}</ErrorText>}
      {state.enabled && <PairHere origin={state.clientOrigin} />}
      {state.verify && (
        <div class="settings-rows">
          <p>This relay makes an account only for a verified email address.</p>
          <ol>
            <li>
              Enter your email address on{" "}
              <a href={state.verify.url} target="_blank" rel="noreferrer">
                the relay's page
              </a>
              . Turning remote access on here opens it in your browser.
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
      {/* Before remote access is on here, a code is entered, not made: one row, not two alike. */}
      {!code.enter && <JoinCodeRow state={state} />}
      {code.enter && (
        <>
          <Input label="Join code from another desktop (optional)" value={join} onInput={setJoin} disabled={readOnly} />
          <Input label="Invite (optional)" value={invite} onInput={setInvite} disabled={readOnly} />
          <p class="muted">Leave both empty for a new account. A join code, made on another desktop of yours, adds this one to that desktop's account. An invite is the code a relay that lets in only invited desktops gives you.</p>
        </>
      )}

      <h3>Account</h3>
      {state.accountError && (
        <>
          <ErrorText as="p">{sentence(state.accountError)}</ErrorText>
          <Button onClick={load}>Try again</Button>
        </>
      )}
      {!account && !state.accountError && <p class="muted">Turn remote access on to register with the relay.</p>}
      {account && (
        <>
          {accountRows(state).map(([k, v]) =>
            k === "Plan" ? (
              <Plan key={k} state={state} plan={v} />
            ) : (
              <Row key={k} label={k}>
                <span>{v}</span>
              </Row>
            ),
          )}
          <Desktops state={state} loads={loads} onChanged={load} />
          <DeleteAccount account={account} local={state.local} onDeleted={load} />
        </>
      )}

      <h3>Relay</h3>
      <Input
        label="Relay"
        hint={state.local ? relayHint(fallback) : `Only ${app.machine} itself can change it.`}
        value={relay}
        onInput={setRelay}
        disabled={readOnly || !state.local}
      />
      {/* It fills the field, and Change relay asks as for any other. */}
      {state.local && fallback && relay.trim() !== fallback && (
        <Button variant="link" disabled={readOnly} onClick={() => setRelay(fallback)}>
          Use the default relay
        </Button>
      )}
      {state.local && relay.trim() !== state.relay && (
        <div class="settings-actions">
          <Button onClick={() => setAsking("relay")}>Change relay...</Button>
          <Button variant="link" onClick={() => setRelay(state.relay)}>
            Keep {state.relay}
          </Button>
        </div>
      )}

      {asking === "off" && (
        <RemoteConfirm title="Turn remote access off?" action="Turn off" variant="primary-danger" onConfirm={() => (setAsking(undefined), set(false))} onCancel={() => setAsking(undefined)}>
          <p>All remote devices disconnect. They stay paired, and connect again once it is back on.</p>
          {!state.local && <p>You are on one of them, so you will lose this connection. Only someone at {app.machine} can turn it on again.</p>}
        </RemoteConfirm>
      )}
      {asking === "relay" && (
        <RemoteConfirm title="Change relay?" action="Change relay" variant="primary" onConfirm={() => (setAsking(undefined), set(true, relay.trim()))} onCancel={() => setAsking(undefined)}>
          <p>Every device has to pair again.</p>
        </RemoteConfirm>
      )}
    </div>
  );
}
