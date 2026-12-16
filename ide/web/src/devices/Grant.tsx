// Making a pairing link, verifying a device and raising its role. A
// remote device confirms each with its passkey; this computer needs none. The
// box starts unticked, and nothing can be confirmed until it is ticked.
import { useContext, useState } from "preact/hooks";
import type { Device, GrantProof } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { useNow } from "../app/now.ts";
import { Button, Checkbox, Dialog, ErrorText, Status } from "../controls/index.ts";
import type { Target } from "../net/remote/grant.ts";
import { SafetyCode } from "./Code.tsx";
import { QRCode } from "./QRCode.tsx";
import { compareThenOwner, grantReady, deviceName, timeLeft } from "./model.ts";
import { RemoteContext } from "./Remote.tsx";
import { copy, Loading } from "../app/bits.tsx";
import { ReadFailed } from "../app/ReadFailed.tsx";

/** compared: the codes were compared a moment ago, as the device was verified. */
export type GrantAsk = { kind: "owner" | "verify"; device: Device; compared?: boolean } | { kind: "link" };

/**
 * What Make Owner says straight after Verify. The phone has opened the
 * machine by then, and no longer shows its code to compare again.
 */
export const comparedText = "You compared its safety code when you verified it.";

/** onVerified, when given, follows a device verified, in place of onClose. */
export function Grant({ ask, onClose, onVerified }: { ask: GrantAsk; onClose: () => void; onVerified?: () => void }) {
  const app = useApp();
  const remote = useContext(RemoteContext);
  const device = ask.kind === "link" ? undefined : ask.device;
  const compared = ask.kind === "owner" && ask.compared === true;
  const [ticked, setTicked] = useState(compared);
  const [proof, setProof] = useState<GrantProof>();
  const step = useAction<"passkey" | "grant" | "refuse">();
  const { busy, setError } = step;
  const [link, setLink] = useState<{ url: string; expiresAt: string; qr?: string[] | undefined; copied?: boolean }>();
  const left = useTimeLeft(link?.expiresAt);

  // A remote device works the code out itself from the keys; this computer
  // shows the host's.
  const granting = remote?.granting;
  const worked = useLoad(() => granting!.target(app.transport, device!.id), [device?.id], { skip: !device || !granting });
  const target: Target | undefined = device && !remote ? { id: device.id, code: device.safetyCode, fingerprint: device.fingerprint } : worked.value;
  const error = step.error;

  const ready = grantReady({ needsCode: !!device, hasCode: !!target, ticked, needsPasskey: !!remote, hasProof: !!proof });

  const run = async (what: NonNullable<typeof busy>, act: () => Promise<void>) => {
    // A nonce is good once.
    if (!(await step.run(act, what))) setProof(undefined);
  };

  const passkey = () =>
    run("passkey", async () => {
      const g = remote!.granting!;
      setProof(
        ask.kind === "link"
          ? await g.prove(app.transport, "devices.startPairing")
          : await g.prove(app.transport, ask.kind === "verify" ? "devices.verify" : "devices.setRole", ask.kind === "verify" ? "watch" : "owner", target),
      );
    });

  const grant = () =>
    run("grant", async () => {
      const extra = proof ? { grant: proof } : {};
      if (ask.kind === "link") {
        const made = await app.transport.call("devices.startPairing", extra);
        setLink({ url: made.url, expiresAt: made.expiresAt, qr: made.qr });
        return;
      }
      if (ask.kind === "verify") {
        await app.transport.call("devices.verify", { fingerprint: target!.fingerprint, yes: true, ...extra });
        return void (onVerified ?? onClose)();
      }
      // The fingerprint of the code compared: a device paired by email needs it.
      await app.transport.call("devices.setRole", { id: ask.device.id, role: "owner", fingerprint: target!.fingerprint, ...extra });
      onClose();
    });

  const refuse = () =>
    run("refuse", async () => {
      await app.transport.call("devices.verify", { fingerprint: target!.fingerprint, yes: false });
      onClose();
    });

  if (link) {
    // A new link needs the passkey again on a remote device, so it goes back to that step.
    const again = () => {
      if (!remote) return void grant();
      setLink(undefined);
      setProof(undefined);
    };
    return (
      <Dialog key="link" title="Pair a device" onCancel={onClose} actions={<Button onClick={onClose}>Close</Button>}>
        {left && link.qr?.length ? <QRCode large rows={link.qr} label="QR code of the pairing link" /> : null}
        {left ? (
          <>
            <p>Scan the code with your phone's camera, or open the link on a phone or laptop.</p>
            <div class="pair-link">
              <p class="devices-link">{link.url}</p>
              <Button
                onClick={() =>
                  void copy(link.url).then((ok) => (ok ? setLink({ ...link, copied: true }) : setError("The browser did not allow copying.")))
                }
              >
                {link.copied ? "Copied" : "Copy link"}
              </Button>
            </div>
            <p class="muted" role="timer">
              Works once. Expires in {left}.
            </p>
            <p class="muted">Once the device opens it, this moves on to checking its safety code.</p>
          </>
        ) : (
          <>
            <p role="status">This link has expired.</p>
            <Button variant="primary" busyLabel={busy === "grant" ? "Making..." : undefined} onClick={again}>
              New link
            </Button>
          </>
        )}
        {error && <ErrorText>{error}</ErrorText>}
        <p class="muted">Anyone with this link can ask to pair, so send it only to your own device.</p>
      </Dialog>
    );
  }

  const name = device ? deviceName(device) : "";
  const title =
    ask.kind === "link" ? "Pair a new device?" : ask.kind === "verify" ? `Verify "${name}"?` : device?.needsCode ? compareThenOwner : `Make "${name}" an Owner?`;
  const action = ask.kind === "link" ? "Make link" : ask.kind === "verify" ? "Verify" : "Grant access";
  return (
    <Dialog
      key="ask"
      title={title}
      onCancel={onClose}
      actions={
        <>
          <Button
            variant="primary"
            busyLabel={busy === "grant" ? "Granting..." : undefined}
            disabledReason={ready.whyNotGrant}
            onClick={() => void grant()}
          >
            {action}
          </Button>
          {ask.kind === "verify" && (
            <Button variant="danger" busyLabel={busy === "refuse" ? "Refusing..." : undefined} disabledReason={target ? undefined : "No code yet"} onClick={() => void refuse()}>
              It does not match
            </Button>
          )}
          <Button initialFocus onClick={onClose}>
            Cancel
          </Button>
        </>
      }
    >
      {ask.kind === "link" && (
        <p>
          A one-time link, and a QR code, for your phone or another computer to pair with {app.machine}. The device then shows a safety code: when it matches the one shown here, the device is yours, and it can watch your sessions. You can make it an Owner.
        </p>
      )}
      {ask.kind === "owner" && <p>It will be able to type in terminals, run commands, change files and grant access to others.</p>}
      {ask.kind === "verify" && <p>It will be able to watch.</p>}
      {compared && <p>{comparedText}</p>}
      {device && !compared && (
        <>
          <p>That device must show this safety code:</p>
          {target ? <SafetyCode code={target.code} /> : <Loading text="Loading..." />}
          <Checkbox
            label="The codes match"
            checked={ticked}
            disabled={!target}
            onChange={(v) => {
              setTicked(v);
              setProof(undefined);
            }}
          />
        </>
      )}
      {remote && (
        <>
          <p>Confirm it is you</p>
          <Button busyLabel={busy === "passkey" ? "Waiting for the passkey..." : undefined} disabledReason={ready.passkey ? undefined : "Tick the box first"} onClick={() => void passkey()}>
            Use passkey on this device
          </Button>
          <Status text={proof ? `Confirmed. Press ${action} within two minutes.` : undefined} />
        </>
      )}
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
      <ReadFailed load={worked} />
      <p class="muted">
        This is logged. You can revoke the device in Devices.
      </p>
    </Dialog>
  );
}

/** What a link has left, read again each second; undefined once it has expired or with no link. */
function useTimeLeft(expiresAt: string | undefined): string | undefined {
  const now = useNow(!!expiresAt, 1000);
  return expiresAt ? timeLeft(expiresAt, now) : undefined;
}
