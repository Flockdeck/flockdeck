// The remote client's own screens: pair, choose a machine, and why a machine
// cannot be reached. The window itself is the same Shell as on the desk.
import { useEffect, useMemo, useState } from "preact/hooks";
import "../devices/devices.css";
import { Controller } from "../app/controller.ts";
import { App } from "../app/ctx.ts";
import { Shell } from "../app/Shell.tsx";
import { widthClass } from "../app/layout.ts";
import { createStore, useStore, type Store } from "../app/store.ts";
import { Banner, Button, Input, Dialog } from "../controls/index.ts";
import { RemoteContext, sealedText } from "../devices/Remote.tsx";
import { createClient } from "../net/client.ts";
import { remoteConnect, type Remote, type Trouble } from "../net/remote/connect.ts";
import { granting } from "../net/remote/grant.ts";
import { cleanName } from "../net/remote/text.ts";
import type { Machine } from "../net/remote/vault.ts";
import { SafetyCode } from "../devices/Code.tsx";
import { HomeScreenHint } from "../phone/pair/hint.tsx";
import { CodeStep } from "./CodeStep.tsx";
import { parseFragment, parseLink, type PairLink } from "./link.ts";
import { enrolPasskey } from "./passkey.ts";
import { Adaptive } from "../phone/app/PhoneShell.tsx";
import { resumePairing, startPairing, type Pairing, type PairState } from "./pairing.ts";

type Screen =
  | { at: "machines" }
  | { at: "name"; link: PairLink }
  | { at: "pairing"; pairing: Pairing }
  | { at: "machine"; machine: Machine };

/** A pairing link's fragment as it arrives in the address. */
export type Incoming = Store<{ fragment: string | undefined }>;

export const incomingLinks = (fragment: string | undefined): Incoming => createStore<{ fragment: string | undefined }>({ fragment });

export function RemoteRoot({ remote, incoming }: { remote: Remote; incoming: Incoming }) {
  const [screen, setScreen] = useState<Screen>({ at: "machines" });
  const { fragment } = useStore(incoming);
  const [badLink, setBadLink] = useState(false);

  useEffect(() => {
    // A link opened over a connected window waits until the user leaves it.
    if (!fragment || screen.at === "machine") return;
    incoming.set({ fragment: undefined });
    const link = parseFragment(fragment);
    setBadLink(!link);
    if (screen.at === "pairing") screen.pairing.stop();
    setScreen(link ? { at: "name", link } : { at: "machines" });
  }, [fragment, screen.at]);

  const home = () => setScreen({ at: "machines" });
  switch (screen.at) {
    case "machines":
      return (
        <Machines
          remote={remote}
          badLink={badLink}
          onLink={(link) => (setBadLink(false), setScreen({ at: "name", link }))}
          onResume={(m) => setScreen({ at: "pairing", pairing: resumePairing(remote, m) })}
          onOpen={(machine) => setScreen({ at: "machine", machine })}
        />
      );
    case "name":
      return (
        <NameDevice
          onCancel={home}
          onPair={(name) => setScreen({ at: "pairing", pairing: startPairing(remote, screen.link, name, { passkey: enrolPasskey }) })}
        />
      );
    case "pairing":
      return (
        <PairingView
          pairing={screen.pairing}
          onLeave={() => (screen.pairing.stop(), home())}
          onDone={async (id) => {
            const machine = await remote.vault.machine(id);
            if (machine) setScreen({ at: "machine", machine });
          }}
        />
      );
    case "machine":
      return <Connected key={screen.machine.id} remote={remote} machine={screen.machine} onLeave={home} />;
  }
}

function Machines(p: {
  remote: Remote;
  badLink: boolean;
  onLink: (l: PairLink) => void;
  onResume: (m: Machine) => void;
  onOpen: (m: Machine) => void;
}) {
  const [held, setHeld] = useState<{ machines: Machine[]; pending: Machine[] }>();
  const [pasted, setPasted] = useState("");
  const [error, setError] = useState<string>();
  const [forgetting, setForgetting] = useState<Machine>();
  const load = () =>
    Promise.all([p.remote.vault.machines(), p.remote.vault.pending()]).then(
      ([machines, pending]) => setHeld({ machines, pending }),
      () => setError("This browser would not open its storage. A private window may not keep a pairing."),
    );
  useEffect(() => void load(), []);
  const add = () => {
    const link = parseLink(pasted);
    if (link) p.onLink(link);
    else setError("That is not a whole pairing link.");
  };
  return (
    <main class="remote-page">
      <h1>Flockdeck</h1>
      {p.badLink && <Banner tone="error" title="That pairing link is not whole. Make a new one." />}
      {held?.machines.map((m) => (
        <div class="remote-actions" key={m.id}>
          <Button variant="primary" onClick={() => p.onOpen(m)}>
            Open {m.name}
          </Button>
          <Button onClick={() => setForgetting(m)}>Forget this machine</Button>
        </div>
      ))}
      {held?.pending
        // One already matched may have been verified while the page was away.
        .filter((m) => m.matched || !m.expiresAt || Date.parse(m.expiresAt) > Date.now())
        .map((m) => (
          <Button key={m.id} onClick={() => p.onResume(m)}>
            Continue pairing with {m.name}
          </Button>
        ))}
      {forgetting && (
        <Banner tone="warning" title={`Forget ${forgetting.name}? You will need a new pairing link.`}>
          <div class="remote-actions">
            <Button variant="danger" onClick={() => void p.remote.vault.forget(forgetting.id).then(() => (setForgetting(undefined), load()))}>
              Forget this machine
            </Button>
            <Button onClick={() => setForgetting(undefined)}>Cancel</Button>
          </div>
        </Banner>
      )}
      <form onSubmit={(e) => (e.preventDefault(), add())}>
        <Input label="Pairing link" value={pasted} onInput={(v) => (setPasted(v), setError(undefined))} error={error} />
      </form>
      <Button onClick={add}>Pair a machine</Button>
      <p class="muted">
        Run <code>flockdeck remote pair</code> on the machine, then open the link or scan its code. On an iPhone, add this page to the home screen, or
        Safari deletes the pairing after a week unused.
      </p>
      <p class="muted">{sealedText}</p>
    </main>
  );
}

function NameDevice(p: { onPair: (name: string) => void; onCancel: () => void }) {
  const [name, setName] = useState("");
  const clean = cleanName(name, "");
  const go = () => {
    if (clean) p.onPair(clean);
  };
  return (
    <main class="remote-page">
      <h1>Pair a machine</h1>
      <form onSubmit={(e) => (e.preventDefault(), go())}>
        <Input label="Name this device" value={name} onInput={setName} />
      </form>
      <div class="remote-actions">
        <Button variant="primary" disabledReason={clean ? undefined : "A name is needed"} onClick={go}>
          Pair
        </Button>
        <Button onClick={p.onCancel}>Cancel</Button>
      </div>
      <p class="muted">{sealedText}</p>
    </main>
  );
}

export function PairingView(p: { pairing: Pairing; onLeave: () => void; onDone: (id: string) => void }) {
  const [state, setState] = useState<PairState>(p.pairing.state);
  useEffect(() => {
    const off = p.pairing.watch(setState);
    setState(p.pairing.state);
    return off;
  }, [p.pairing]);
  useEffect(() => {
    if (state.step === "done") p.onDone(state.id);
  }, [state.step]);
  const page = (title: string, ...body: preact.ComponentChildren[]) => (
    // Keyed by step, so no button's focus carries over into the next one.
    <main class="remote-page" key={state.step}>
      <h1>{title}</h1>
      {body}
    </main>
  );
  const back = <Button onClick={p.onLeave}>Back</Button>;
  switch (state.step) {
    case "creating":
      return page("Creating keys...", <Button onClick={p.onLeave}>Cancel</Button>);
    case "code":
      return page(
        `Pair with ${state.machine}`,
        <CodeStep
          machine={state.machine}
          code={<SafetyCode code={state.code} />}
          footer={<HomeScreenHint />}
          sameName={state.sameName}
          onMatches={() => void p.pairing.matches()}
          onDoesNotMatch={() => void p.pairing.doesNotMatch()}
        />,
      );
    case "waiting":
      return page(
        `Waiting to be verified on ${state.machine}.`,
        <p>
          Run <code>flockdeck remote verify</code> there.
        </p>,
        <div class="remote-actions">
          <Button onClick={p.onLeave}>Cancel</Button>
          <Button onClick={() => void p.pairing.doesNotMatch()}>It does not match</Button>
        </div>,
      );
    case "done":
      return page(`Paired with ${state.machine}`);
    case "failed":
      return page(
        "Pairing failed",
        <p>{state.reason ?? "The link expired or the machine refused this device. Run flockdeck remote pair on the machine for a new link."}</p>,
        back,
      );
    case "mismatch":
      return page("Pairing stopped", <p>The codes did not match. The new keys are deleted.</p>, back);
    case "mismatchAfterYes":
      return page(
        `Revoke this device on ${state.machine}`,
        <p>
          {state.machine} may already trust a device with these codes. On {state.machine}, run flockdeck remote revoke and choose {state.deviceName}.
        </p>,
        back,
      );
    case "wrongHost":
      return page("This is not the machine you paired with", <p>Nothing was sent.</p>, back);
    case "outdated":
      return page("Update this page to continue", <Button onClick={() => location.reload()}>Reload</Button>);
  }
}

function Connected({ remote, machine, onLeave }: { remote: Remote; machine: Machine; onLeave: () => void }) {
  const live = useMemo(() => {
    const trouble = createStore<{ is: Trouble }>({ is: undefined });
    const transport = createClient(
      remoteConnect(remote, machine, (is) => trouble.set({ is })),
      { backoff: remote.secure.backoff() },
    );
    return { trouble, app: new Controller(transport, localStorage, innerWidth) };
  }, [machine.id]);
  useEffect(
    () => () => {
      live.app.dispose();
      live.app.transport.close();
    },
    [live],
  );
  const grant = useMemo(() => granting(remote.secure, remote.vault, machine), [machine.id]);
  const { is } = useStore(live.trouble);
  const { conn, everConnected } = useStore(live.app.store);
  const [asking, setAsking] = useState<{ title: string; text: string; action: string; run: () => void }>();
  const leave = () => {
    if (live.app.buffers.dirty().length === 0) onLeave();
    else setAsking({ title: "Leave this machine?", text: "Unsaved text will be lost.", action: "Leave", run: onLeave });
  };
  const name = machine.name;
  const stop = is === "host_key";
  const [title, text] = stop
    ? ["This is not the machine you paired with", `The identity key of ${name} changed. Nothing was sent.`]
    : is === "version"
      ? ["Update this page to continue", "Retrying meanwhile."]
      : is === "refused"
        ? [`${name} refused this device`, "It may have been revoked. Retrying meanwhile."]
        : is === "pending"
          ? [`Waiting to be verified on ${name}.`, "Run flockdeck remote verify there."]
          : [conn.status === "disconnected" ? "Machine unreachable" : `Connecting to ${name}...`, conn.status === "disconnected" ? "" : "Setting up encryption."];
  const ask = asking && (
    <Dialog
      title={asking.title}
      onCancel={() => setAsking(undefined)}
      actions={
        <>
          <Button variant="primary-danger" onClick={() => (setAsking(undefined), asking.run())}>
            {asking.action}
          </Button>
          <Button initialFocus onClick={() => setAsking(undefined)}>
            Cancel
          </Button>
        </>
      }
    >
      <p>{asking.text}</p>
    </Dialog>
  );
  const screen = (
    <main class="remote-page">
      <h1>{title}</h1>
      <p>{text}</p>
      <div class="remote-actions">
        {!stop && conn.status === "disconnected" && <Button onClick={() => live.app.transport.retryNow()}>Retry now</Button>}
        {is === "version" && <Button onClick={() => location.reload()}>Reload</Button>}
        {stop && (
          // Its stored keys name a machine that has changed.
          <Button
            variant="danger"
            onClick={() =>
              setAsking({ title: `Forget ${name}?`, text: "You will need a new pairing link.", action: "Forget", run: () => void remote.vault.forget(machine.id).then(leave) })
            }
          >
            Forget this machine
          </Button>
        )}
        <Button onClick={leave}>{stop ? "Choose another machine" : conn.status === "connecting" ? "Cancel" : "Back"}</Button>
      </div>
    </main>
  );
  // On a phone the companion draws its own connecting and unreachable screens.
  const plain = (is === undefined || is === "unreachable") && widthClass(innerWidth) === "phone";
  if (!everConnected && !plain)
    return (
      <>
        {screen}
        {ask}
      </>
    );
  return (
    <App.Provider value={live.app}>
      <RemoteContext.Provider value={{ leave, refused: is === "refused", granting: grant }}>
        <Adaptive desk={() => <Shell />} />
        {/* Over the window, so unsaved text stays held beneath. */}
        {stop && <div class="remote-over">{screen}</div>}
        {ask}
      </RemoteContext.Provider>
    </App.Provider>
  );
}
