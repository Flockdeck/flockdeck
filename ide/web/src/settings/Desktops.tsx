// The desktops on the relay account, and the join code that adds one.
import { useRef, useState } from "preact/hooks";
import type { Desktop, JoinCode, RemoteState } from "../../../proto/ts/proto.ts";
import { Announce, Button, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { whenGone } from "../controls/opener.ts";
import { sentence } from "../app/text.ts";
import { QRCode } from "../devices/QRCode.tsx";
import { RemoteConfirm } from "./RemoteConfirm.tsx";
import { Row } from "./Row.tsx";
import { desktopState, joinCode, joinCommand } from "./model.ts";
import { Waiting } from "../app/ReadFailed.tsx";

/** The join code row, and the code once one is made. */
export function JoinCodeRow({ state }: { state: RemoteState }) {
  const app = useApp();
  useAppPick("conn");
  const [code, setCode] = useState<JoinCode>();
  const making = useAction();
  const { reason } = joinCode(state);
  const make = () => void making.run(async () => setCode(await app.transport.call("remote.joinCode", {})));
  return (
    <>
      <Row label="Add another desktop" help="Makes a join code that puts another desktop on this account.">
        <Button small disabledReason={reason} disabled={app.readOnly} busyLabel={making.busy ? "Making..." : undefined} onClick={make}>
          Create code
        </Button>
      </Row>
      {making.error && <ErrorText as="p">{sentence(making.error)}</ErrorText>}
      <Announce text={code && !reason ? `Join code made. It works once, until ${new Date(code.expiresAt).toLocaleTimeString()}.` : ""} />
      {code && !reason && (
        <div class="settings-rows">
          <p>
            Join code <code>{code.code}</code>, which works once. Expires at {new Date(code.expiresAt).toLocaleTimeString()}.
          </p>
          <p>On the other desktop, run:</p>
          <code class="join-command">{joinCommand(code.code)}</code>
          {!!code.qr?.length && (
            <div class="settings-qr">
              <QRCode rows={code.qr} label="QR code of the join code" />
              <p class="muted">To carry the code to the other desktop, scan it with your phone.</p>
            </div>
          )}
        </div>
      )}
    </>
  );
}

/** The desktops on the account, each with its Remove button. loads counts the reads of the remote state, and each one reads the list again. */
export function Desktops({ state, loads, onChanged }: { state: RemoteState; loads: number; onChanged: () => void }) {
  const app = useApp();
  useAppPick("conn");
  const [asking, setAsking] = useState<Desktop>();
  const removing = useAction();
  const busy = !!removing.busy;
  const desktops = useLoad(() => {
    // A failed removal is old news once the list is read again.
    removing.setError(undefined);
    return app.transport.call("remote.desktops", {}).then((r) => r.desktops);
  }, [loads]);
  const list = desktops.value;
  const rows = useRef<HTMLUListElement>(null);
  const remove = (d: Desktop) => {
    setAsking(undefined);
    // The row goes, with the Remove button the dialog gives the focus back to:
    // the focus goes on to the row below, or else the one above.
    const row = [...(rows.current?.children ?? [])].find((li) => (li as HTMLElement).dataset.desktop === d.id);
    const near = (row?.nextElementSibling ?? row?.previousElementSibling)?.querySelector<HTMLElement>("button");
    void removing.run(async () => {
      await app.transport.call("remote.removeDesktop", { id: d.id });
      desktops.set((l) => (l ?? []).filter((x) => x.id !== d.id));
      // Said here, it wins over the dialog's own guess of a control nearby,
      // which can be the next field on the page rather than the next row.
      if (row) whenGone(row, () => near?.isConnected && near.focus());
      onChanged();
    });
  };

  const failed = desktops.error && sentence(desktops.error);
  const error = removing.error ? sentence(removing.error) : failed;
  let body;
  if (failed && !list)
    body = (
      <>
        <ErrorText as="p">{failed}</ErrorText>
        <Button onClick={() => void desktops.again()}>Try again</Button>
      </>
    );
  else if (!list) body = <Waiting text="Loading..." load={desktops} />;
  else
    body = (
      <>
        {error && <ErrorText as="p">{error}</ErrorText>}
        <ul class="settings-desktops" aria-label="Desktops on the account" ref={rows}>
          {list.map((d) => (
            <li key={d.id} data-desktop={d.id}>
              <span class="grow">
                <b>{d.name}</b> <span class="muted">{d.self ? (state.local ? "This desktop" : "You are connected to this one") : desktopState(d)}</span>
              </span>
              <Button
                small
                label={`Remove ${d.name}`}
                disabledReason={d.self || state.local ? undefined : "Remove other desktops from a desktop on the account"}
                disabled={app.readOnly || busy}
                onClick={() => setAsking(d)}
              >
                Remove...
              </Button>
            </li>
          ))}
        </ul>
      </>
    );
  const name = asking?.self ? app.machine : asking?.name;
  return (
    <>
      <h3>Desktops</h3>
      {body}
      {asking && (
        <RemoteConfirm title={`Remove ${name} from the account?`} action="Remove" variant="primary-danger" onConfirm={() => remove(asking)} onCancel={() => setAsking(undefined)}>
          {asking.self ? (
            <>
              <p>Remote access on {name} turns off and its relay credential is deleted. Paired devices are kept.</p>
              {state.local ? (
                <p>To join an account again, turn remote access on.</p>
              ) : (
                <p>You are connected through the relay, so this connection ends. Only someone at {name} can turn remote access on again.</p>
              )}
            </>
          ) : (
            <p>It can no longer be reached through the relay. The desktops and devices it added stay.</p>
          )}
        </RemoteConfirm>
      )}
    </>
  );
}
