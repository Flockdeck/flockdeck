// The desktops on the relay account, and the join code that adds one. A host
// older than both, such as 1.0.3, answers that it has no such method, and is
// asked to update rather than shown an error.
import { useEffect, useState } from "preact/hooks";
import type { Desktop, JoinCode, RemoteState } from "../../../proto/ts/proto.ts";
import { Button, ErrorText, Placeholder } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { sentence } from "../app/text.ts";
import { RemoteConfirm } from "./RemoteConfirm.tsx";
import { Row } from "./Row.tsx";
import { desktopState, joinCode, joinCommand, olderHost, olderHostText } from "./model.ts";

/** Where the host is, as the update notice names it. */
const where = (s: RemoteState, machine: string) => (s.local ? "this computer" : machine);

/** The join code row, and the code once one is made. */
export function JoinCodeRow({ state }: { state: RemoteState }) {
  const app = useApp();
  const [code, setCode] = useState<JoinCode>();
  const [older, setOlder] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [busy, setBusy] = useState(false);
  const { reason } = joinCode(state);
  const make = () => {
    setBusy(true);
    setFailed(undefined);
    app.transport
      .call("remote.joinCode", {})
      .then(setCode, (e: Error) => (olderHost(e) ? setOlder(true) : setFailed(sentence(e.message))))
      .finally(() => setBusy(false));
  };
  return (
    <>
      <Row label="Join code for another computer" help="Puts another computer on this account.">
        <Button small disabledReason={reason} disabled={app.readOnly || older} busyLabel={busy ? "Making..." : undefined} onClick={make}>
          Create code
        </Button>
      </Row>
      {older && <p class="muted">{olderHostText(where(state, app.machine))}</p>}
      {failed && <ErrorText as="p">{failed}</ErrorText>}
      {code && !reason && (
        <div class="settings-rows" role="status">
          <p>
            Join code <code>{code.code}</code>, which works once. Expires at {new Date(code.expiresAt).toLocaleTimeString()}.
          </p>
          <p>On the other computer, run:</p>
          <code class="join-command">{joinCommand(code.code)}</code>
        </div>
      )}
    </>
  );
}

/** The desktops on the account, each with its Remove button. loads counts the reads of the remote state, so that each read the list too. */
export function Desktops({ state, loads, onChanged }: { state: RemoteState; loads: number; onChanged: () => void }) {
  const app = useApp();
  const [list, setList] = useState<Desktop[]>();
  const [older, setOlder] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [asking, setAsking] = useState<Desktop>();
  const [busy, setBusy] = useState(false);
  const load = () => {
    setFailed(undefined);
    app.transport.call("remote.desktops", {}).then(
      (r) => setList(r.desktops),
      (e: Error) => (olderHost(e) ? setOlder(true) : setFailed(sentence(e.message))),
    );
  };
  useEffect(load, [loads]);
  const remove = (d: Desktop) => {
    setAsking(undefined);
    setBusy(true);
    app.transport
      .call("remote.removeDesktop", { id: d.id })
      .then(
        () => (setList((l) => l?.filter((x) => x.id !== d.id)), onChanged()),
        (e: Error) => setFailed(sentence(e.message)),
      )
      .finally(() => setBusy(false));
  };

  let body;
  if (older) body = <p class="muted">{olderHostText(where(state, app.machine))}</p>;
  else if (failed && !list)
    body = (
      <>
        <ErrorText as="p">{failed}</ErrorText>
        <Button onClick={load}>Retry</Button>
      </>
    );
  else if (!list) body = <Placeholder>Loading...</Placeholder>;
  else
    body = (
      <>
        {failed && <ErrorText as="p">{failed}</ErrorText>}
        <ul class="settings-desktops">
          {list.map((d) => (
            <li key={d.id}>
              <span class="grow">
                <b>{d.name}</b> <span class="muted">{d.self ? (state.local ? "This computer" : "You are connected to this one") : desktopState(d)}</span>
              </span>
              <Button small disabled={app.readOnly || busy} onClick={() => setAsking(d)}>
                Remove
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
