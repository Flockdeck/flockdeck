// b-grant: making a pairing link, verifying a device and raising its role. A
// remote device confirms each with its passkey; this computer needs none. The
// box starts unticked, and nothing can be confirmed until it is ticked.
import { useContext, useEffect, useState } from "preact/hooks";
import type { Device, GrantProof } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { Button, Checkbox, Dialog } from "../controls/index.ts";
import type { Target } from "../net/remote/grant.ts";
import { SafetyCode } from "./Code.tsx";
import { grantReady, deviceName } from "./model.ts";
import { RemoteContext } from "./Remote.tsx";

export type GrantAsk = { kind: "owner" | "verify"; device: Device } | { kind: "link" };

export function Grant({ ask, onClose }: { ask: GrantAsk; onClose: () => void }) {
  const app = useApp();
  const remote = useContext(RemoteContext);
  const device = ask.kind === "link" ? undefined : ask.device;
  const [target, setTarget] = useState<Target>();
  const [ticked, setTicked] = useState(false);
  const [proof, setProof] = useState<GrantProof>();
  const [busy, setBusy] = useState<"passkey" | "grant" | "refuse">();
  const [error, setError] = useState<string>();
  const [link, setLink] = useState<{ url: string; copied?: boolean }>();

  // A remote device works the code out itself from the keys; this computer
  // shows the host's.
  useEffect(() => {
    if (!device) return;
    if (remote?.granting) {
      remote.granting.target(app.transport, device.id).then(setTarget, (e: Error) => setError(e.message));
    } else if (!remote) {
      setTarget({ id: device.id, code: device.safetyCode, fingerprint: device.fingerprint });
    }
  }, [device?.id]);

  const ready = grantReady({ needsCode: !!device, hasCode: !!target, ticked, needsPasskey: !!remote, hasProof: !!proof });

  const run = async (what: NonNullable<typeof busy>, act: () => Promise<void>) => {
    setBusy(what);
    setError(undefined);
    try {
      await act();
    } catch (e) {
      setError((e as Error).message);
      // A nonce is good once.
      setProof(undefined);
    }
    setBusy(undefined);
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
        setLink({ url: (await app.transport.call("devices.startPairing", extra)).url });
        return;
      }
      if (ask.kind === "verify") await app.transport.call("devices.verify", { fingerprint: target!.fingerprint, yes: true, ...extra });
      else await app.transport.call("devices.setRole", { id: ask.device.id, role: "owner", ...extra });
      onClose();
    });

  const refuse = () =>
    run("refuse", async () => {
      await app.transport.call("devices.verify", { fingerprint: target!.fingerprint, yes: false });
      onClose();
    });

  if (link) {
    return (
      <Dialog key="link" title="Pairing link" onCancel={onClose} actions={<Button onClick={onClose}>Close</Button>}>
        <p>Open on your phone or laptop. Works once, 10 minutes. Then verify the device here.</p>
        <p class="devices-link">{link.url}</p>
        <Button
          onClick={() =>
            void navigator.clipboard.writeText(link.url).then(
              () => setLink({ ...link, copied: true }),
              () => setError("The browser did not allow copying."),
            )
          }
        >
          {link.copied ? "Copied" : "Copy"}
        </Button>
        <p class="muted">Anyone with this link can ask to pair. Do not paste it into a terminal.</p>
      </Dialog>
    );
  }

  const name = device ? deviceName(device) : "";
  const title = ask.kind === "link" ? "Pair a new device?" : ask.kind === "verify" ? `Verify "${name}"?` : `Make "${name}" an owner?`;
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
            disabledReason={ready.grant ? undefined : "Confirm first"}
            onClick={() => void grant()}
          >
            {action}
          </Button>
          {ask.kind === "verify" && (
            <Button variant="danger" busyLabel={busy === "refuse" ? "Removing..." : undefined} disabledReason={target ? undefined : "No code yet"} onClick={() => void refuse()}>
              It does not match
            </Button>
          )}
          <Button initialFocus onClick={onClose}>
            Cancel
          </Button>
        </>
      }
    >
      {ask.kind === "owner" && <p>It will be able to type in terminals, run commands, change files and grant access to others.</p>}
      {ask.kind === "verify" && <p>It will be able to watch.</p>}
      {device && (
        <>
          <p>Safety code on that device must read</p>
          {target ? <SafetyCode code={target.code} /> : <p class="muted">Loading...</p>}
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
          {proof && <p role="status">Confirmed. Press {action} within two minutes.</p>}
        </>
      )}
      {error && (
        <div class="field-error" role="alert">
          {error}
        </div>
      )}
      <p class="muted">
        Logged with time and device. Revoke any time in Devices. A full device can already open a shell on {app.machine}, so this guards against
        accidents more than against a thief with your unlocked device.
      </p>
    </Dialog>
  );
}
