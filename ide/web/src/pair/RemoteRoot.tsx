// The remote client's own screens: pair, choose a machine, and why a machine
// cannot be reached. The window itself is the same Shell as on the desk.
import { forgetDrafts } from "../app/draft.ts";
import { errorText } from "../app/errors.ts";
import { useOneAtATime } from "../app/action.ts";
import { sentence } from "../app/text.ts";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { focusable, usable } from "../controls/opener.ts";
import "../devices/devices.css";
import { Controller } from "../app/controller.ts";
import { App } from "../app/ctx.ts";
import { viewportOf, widthClass } from "../app/layout.ts";
import { createStore, useCurrent, useSelect, useStore, type Store } from "../app/store.ts";
import { backEntry, type BackEntry } from "../phone/app/back.ts";
import { Banner, Button, Input, Dialog, ErrorText } from "../controls/index.ts";
import { ForgetMachine, RemoteContext, sealedText } from "../devices/Remote.tsx";
import { retryHelps, unreachableText } from "../devices/model.ts";
import { createClient } from "../net/client.ts";
import { retryOnReturn } from "../net/wake.ts";
import { machineBackoff, remoteConnect, type Remote, type Trouble } from "../net/remote/connect.ts";
import { granting } from "../net/remote/grant.ts";
import { cleanName } from "../net/remote/name.ts";
import { hostId, StorageUnavailable, type Machine } from "../net/remote/vault.ts";
import { SafetyCode } from "../devices/Code.tsx";
import { HomeScreenHint } from "../phone/pair/hint.tsx";
import { CodeStep, sameNameText } from "./CodeStep.tsx";
import { parseEmailFragment, parseFragment, parseLink, type PairLink } from "./link.ts";
import { askForLink, emailRelayText, linkSentText, machineCode, openEmailLink, unconfirmedText, type EmailPairing, type EmailState } from "./emailpair.ts";
import { enrolPasskey } from "./passkey.ts";
import { Adaptive } from "../phone/app/Adaptive.tsx";
import { onPushTap, tapIsFor, type Tap } from "../phone/app/pushTap.ts";
import { forgetPush, pushBrowser } from "../notify/push.ts";
import { usePush } from "../notify/usePush.ts";
import { linkFailed, resumePairing, startPairing, type Pairing, type PairState } from "./pairing.ts";

type Screen =
  | { at: "machines" }
  | { at: "name"; link: PairLink }
  | { at: "pairing"; pairing: Pairing }
  | { at: "emailName"; code: string }
  | { at: "email"; pairing: EmailPairing }
  | { at: "machine"; machine: Machine };

/** A pairing link's fragment as it arrives in the address. */
type Incoming = Store<{ fragment: string | undefined }>;

export const incomingLinks = (fragment: string | undefined): Incoming => createStore<{ fragment: string | undefined }>({ fragment });

/** Marks the address as opened by a tap, for the window of the machine opened next. */
const markTap = () => history.replaceState(history.state, "", location.pathname + "?from=push" + location.hash);

/**
 * tap: the page was opened by a tap on a notification. The machine it names
 * opens at once, or the only one; with more and none named, the list says one
 * of them needs you. The window takes the mark out of the address.
 */
export function RemoteRoot({ remote, incoming, tap }: { remote: Remote; incoming: Incoming; tap?: Tap }) {
  const [screen, setScreen] = useState<Screen>({ at: "machines" });
  // Once a machine is open, Back shows the list as it always does.
  const [tapped, setTapped] = useState(tap);
  const open = (machine: Machine, fromTap = false) => {
    if (fromTap) markTap();
    setTapped(undefined);
    setScreen({ at: "machine", machine });
  };
  // A tap while the list is up opens its machine. One over a machine is that window's to handle.
  useEffect(
    () =>
      onPushTap((t) => {
        if (screen.at !== "machines" || !t.machine) return;
        void remote.vault.machine(t.machine).then((m) => m && open(m, true), () => {});
      }),
    [screen.at],
  );
  const { fragment } = useStore(incoming);
  const [badLink, setBadLink] = useState(false);

  useEffect(() => {
    // A link opened over a connected window waits until the user leaves it.
    if (!fragment || screen.at === "machine") return;
    incoming.set({ fragment: undefined });
    const link = parseFragment(fragment);
    const code = parseEmailFragment(fragment);
    setBadLink(!link && !code);
    if (screen.at === "pairing" || screen.at === "email") screen.pairing.stop();
    setScreen(link ? { at: "name", link } : code ? { at: "emailName", code } : { at: "machines" });
  }, [fragment, screen.at]);

  const home = () => setScreen({ at: "machines" });
  // Every screen but the list holds a history entry, so the system's back
  // returns to the list, stopping a pairing under way, instead of leaving the page.
  const shown = useCurrent(screen);
  const entry = useRef<BackEntry>(undefined);
  useEffect(() => {
    const e = backEntry(history, window, () => {
      const s = shown.current;
      if (s.at === "pairing" || s.at === "email") s.pairing.stop();
      home();
    });
    entry.current = e;
    return () => e.stop();
  }, []);
  useEffect(() => entry.current?.set(screen.at !== "machines"), [screen.at]);
  switch (screen.at) {
    case "machines":
      return (
        <Machines
          remote={remote}
          badLink={badLink}
          tap={tapped}
          onLink={(link) => (setBadLink(false), setScreen({ at: "name", link }))}
          onResume={(m) => setScreen({ at: "pairing", pairing: resumePairing(remote, m) })}
          onOpen={(machine) => open(machine)}
        />
      );
    case "name":
      return (
        <NameDevice
          paired={() => remote.vault.machine(hostId(screen.link.fingerprint))}
          onOpen={(machine) => open(machine)}
          onCancel={home}
          onPair={(name) => setScreen({ at: "pairing", pairing: startPairing(remote, screen.link, name, { passkey: enrolPasskey }) })}
        />
      );
    case "emailName":
      return <NameDevice onCancel={home} onPair={(name) => setScreen({ at: "email", pairing: openEmailLink(remote, screen.code, name) })} />;
    case "email":
      return (
        <EmailPairingView
          pairing={screen.pairing}
          onLeave={() => (screen.pairing.stop(), home())}
          onOpen={async (id) => {
            const machine = await remote.vault.machine(id);
            if (machine) open(machine);
          }}
          onConfirm={(id) => remote.vault.confirm(id)}
        />
      );
    case "pairing":
      return (
        <PairingView
          pairing={screen.pairing}
          onLeave={() => (screen.pairing.stop(), home())}
          onDone={async (id) => {
            const machine = await remote.vault.machine(id);
            if (!machine) throw new Error("the paired machine is not stored");
            setScreen({ at: "machine", machine });
          }}
        />
      );
    case "machine":
      return <Connected key={screen.machine.id} remote={remote} machine={screen.machine} onLeave={home} onSwitch={(m) => open(m, true)} />;
  }
}

function Machines(p: {
  remote: Remote;
  badLink: boolean;
  tap: Tap | undefined;
  onLink: (l: PairLink) => void;
  onResume: (m: Machine) => void;
  onOpen: (m: Machine) => void;
}) {
  const [held, setHeld] = useState<{ machines: Machine[]; pending: Machine[] }>();
  const [pasted, setPasted] = useState("");
  const [error, setError] = useState<string>();
  const [forgetting, setForgetting] = useState<Machine>();
  const [comparing, setComparing] = useState<{ machine: Machine; code: string[] }>();
  const [forgetFailed, setForgetFailed] = useState<string>();
  const load = () =>
    Promise.all([p.remote.vault.machines(), p.remote.vault.pending()]).then(
      ([machines, pending]) => (setHeld({ machines, pending }), machines),
      () => (setError(new StorageUnavailable().message), []),
    );
  useEffect(
    () =>
      void load().then((machines) => {
        // A tap that names its desktop opens that one or none: the only
        // other one did not send it.
        const tapped = p.tap && (p.tap.machine ? machines.find((m) => m.id === p.tap!.machine) : machines.length === 1 ? machines[0] : undefined);
        if (tapped) p.onOpen(tapped);
      }),
    [],
  );
  const add = () => {
    const link = parseLink(pasted);
    if (link) p.onLink(link);
    else setError(incompleteLinkText);
  };
  return (
    <main class="remote-page">
      <h1>Flockdeck</h1>
      <p>{landingText}</p>
      {p.badLink && <Banner tone="error" title={incompleteLinkText} />}
      {held && held.machines.length === 0 && <p>{scanToPairText}</p>}
      {held && p.tap && lostPairing(p.tap, held.machines) && <Banner tone="info" title={lostPairingText} />}
      {p.tap && !p.tap.machine && (held?.machines.length ?? 0) > 1 && <Banner tone="info" title="One of these desktops needs you. Open it to see what." />}
      {held?.machines.map((m) => (
        <div class="remote-actions" key={m.id}>
          <Button variant="primary" onClick={() => p.onOpen(m)}>
            Open {m.name}
          </Button>
          <Button onClick={() => setForgetting(m)}>Forget {m.name}</Button>
          {m.unconfirmed && (
            <>
              <p class="is-waiting">{unconfirmedText}</p>
              <Button onClick={() => void machineCode(p.remote, m).then((code) => setComparing({ machine: m, code }))}>Compare the safety code</Button>
            </>
          )}
        </div>
      ))}
      {comparing && (
        <Banner tone="info" title={`The safety code for ${comparing.machine.name}`}>
          <SafetyCode code={comparing.code} />
          <div class="remote-actions">
            <Button variant="primary" onClick={() => void p.remote.vault.confirm(comparing.machine.id).then(() => (setComparing(undefined), load()))}>
              The codes match
            </Button>
            <Button onClick={() => setComparing(undefined)}>Cancel</Button>
          </div>
        </Banner>
      )}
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
          {forgetFailed && <ErrorText as="span">{forgetFailed}</ErrorText>}
          <div class="remote-actions">
            <Button
              variant="danger"
              onClick={() => {
                setForgetFailed(undefined);
                forgetMachine(p.remote, forgetting).then(
                  () => (setForgetting(undefined), load()),
                  (e: unknown) => setForgetFailed(forgetFailedText(forgetting.name, e)),
                );
              }}
            >
              Forget
            </Button>
            <Button onClick={() => (setForgetting(undefined), setForgetFailed(undefined))}>Cancel</Button>
          </div>
        </Banner>
      )}
      {held && held.machines.length > 0 && <p>{addDesktopText}</p>}
      {/* Scanning is the way to pair; a link and email are for when the camera cannot reach the desktop's screen. */}
      <details class="remote-other" open={p.badLink || !!error}>
        <summary>Other ways to pair</summary>
        <p class="muted">{otherWaysText}</p>
        <form onSubmit={(e) => (e.preventDefault(), add())}>
          <Input label="Pairing link" value={pasted} onInput={(v) => (setPasted(v), setError(undefined))} error={error} />
        </form>
        <Button onClick={add}>Pair this device</Button>
        <EmailLink remote={p.remote} />
      </details>
      <HomeScreenHint />
      <p class="muted">{sealedText}</p>
    </main>
  );
}

/** "Email me a link": the relay mails one, for this device, to the account's address. */
function EmailLink({ remote }: { remote: Remote }) {
  const [email, setEmail] = useState("");
  const [sending, setSending] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState<string>();
  const valid = /^[^\s@]+@[^\s@]+$/.test(email.trim());
  // One email at a time, though a second press comes before the button says it is sending.
  const once = useOneAtATime();
  const send = () =>
    void once(() => {
      if (!valid || sending) return Promise.resolve();
      setSending(true);
      setError(undefined);
      return askForLink(remote, email).then(
        () => (setSending(false), setSent(true)),
        // The list above says already that storage is closed to the page.
        (e: unknown) => (setSending(false), setError(e instanceof StorageUnavailable ? undefined : emailRelayText(e))),
      );
    });
  return (
    <form class="remote-email" onSubmit={(e) => (e.preventDefault(), send())}>
      <Input label="Your account's email address" value={email} onInput={(v) => (setEmail(v), setSent(false), setError(undefined))} error={error} />
      <Button disabledReason={valid ? undefined : "Enter your account's email address"} onClick={send}>
        {sending ? "Sending..." : "Email me a link"}
      </Button>
      {sent && <p class="muted">{linkSentText}</p>}
    </form>
  );
}

/** Pairing by an emailed link: each desktop it names, and its safety code. */
export function EmailPairingView(p: { pairing: EmailPairing; onLeave: () => void; onOpen: (id: string) => Promise<void>; onConfirm: (id: string) => Promise<void> }) {
  const [state, setState] = useState<EmailState>(p.pairing.state);
  const [confirmed, setConfirmed] = useState<string[]>([]);
  useEffect(() => {
    const off = p.pairing.watch(setState);
    setState(p.pairing.state);
    return off;
  }, [p.pairing]);
  const back = <Button onClick={p.onLeave}>Back</Button>;
  if (state.step === "opening")
    return (
      <main class="remote-page">
        <h1>Opening the link...</h1>
        <Button onClick={p.onLeave}>Cancel</Button>
      </main>
    );
  if (state.step === "failed")
    return (
      <main class="remote-page">
        <h1>Pairing failed</h1>
        <p>{state.reason}</p>
        {back}
      </main>
    );
  const busy = state.desktops.some((d) => d.state.step === "pairing");
  return (
    <main class="remote-page">
      <h1>Pair by email</h1>
      <p>{state.desktops.length === 0 ? noEmailDesktopsText : emailPairedText}</p>
      {state.desktops.map((d, i) => {
        const id = d.state.step === "done" || d.state.step === "known" ? d.state.id : undefined;
        return (
          <section key={i} class="remote-email-desktop">
            <h2>{d.name}</h2>
            {d.state.step === "pairing" && <p class="muted">Pairing...</p>}
            {d.state.step === "failed" && <p>{d.state.reason === "full" ? desktopFullText : desktopFailedText}</p>}
            {d.state.step === "known" && <p class="muted">Already paired with this device.</p>}
            {d.state.step === "done" && d.state.sameName && <Banner tone="warning" title={sameNameText(d.name)} />}
            {d.state.step === "done" && <SafetyCode code={d.state.code} />}
            {d.state.step === "done" &&
              (confirmed.includes(d.state.id) ? (
                <p class="muted">Confirmed.</p>
              ) : (
                <>
                  <p class="is-waiting">{unconfirmedText}</p>
                  <Button onClick={() => void p.onConfirm(id!).then(() => setConfirmed((was) => [...was, id!]))}>The codes match</Button>
                </>
              ))}
            {id && (
              <Button variant="primary" onClick={() => void p.onOpen(id)}>
                Open {d.name}
              </Button>
            )}
          </section>
        );
      })}
      {!busy && back}
      <p class="muted">{sealedText}</p>
    </main>
  );
}

/** What a pairing by email says once its desktops are listed. channel.md 5.7 quotes it. */
export const emailPairedText =
  "A device paired by email joins as Watch. To confirm it, compare the safety code shown here with the one in Settings > Devices on the machine. To give it full control, make it an Owner at the machine.";

/** What an emailed link that names no desktop says. */
export const noEmailDesktopsText =
  "No machine on this account allows pairing by email right now. Turn it on at the machine under Settings > Devices, or run flockdeck remote email-pairing on there.";

const desktopFailedText = "This desktop did not pair. Check that Flockdeck is running on it, then ask for a new link.";
const desktopFullText = "This desktop has the most devices it can pair. Remove one in Settings > Devices on the desktop, then ask for a new link.";

/** The line under the landing page's title: what the page is for. */
export const landingText = "Use Flockdeck on your desktop from this device. Pair the two once, then open your desktop here.";

/**
 * Whether a notification tap came for a desktop this browser no longer holds:
 * the one it names, or with none named, any. A paired device's storage can be
 * cleared by the browser, which left the page asking to pair with no word of
 * why.
 */
export const lostPairing = (tap: Tap, machines: readonly Machine[]): boolean =>
  tap.machine ? !machines.some((m) => m.id === tap.machine) : machines.length === 0;

/** What the page says when a tap came for a desktop it no longer holds. */
export const lostPairingText = "A notification opened this page, but this browser no longer holds the pairing with that desktop. Its storage may have been cleared. Pair this device again from the desktop.";

/** What the page says with no desktop paired: where the code to scan is. */
export const scanToPairText = "To pair this device, scan the code shown in Flockdeck on your desktop, under Settings > Devices > Pair a device, with this device's camera.";

/** What Other ways to pair says: when a link or email is the way. */
export const otherWaysText = "Paste the link that Pair a device or flockdeck remote pair makes on your desktop, or have a link emailed to you if the desktop allows pairing by email.";

/** What the page says once a desktop is paired: how to add another. */
export const addDesktopText = "To add another desktop, scan the code shown in Flockdeck on it, under Settings > Devices > Pair a device.";

/**
 * paired: the desktop the link is for, if this device is already paired with
 * it, when the link names one; onOpen opens it.
 */
function NameDevice(p: { onPair: (name: string) => void; onCancel: () => void; paired?: () => Promise<Machine | undefined>; onOpen?: (m: Machine) => void }) {
  const [name, setName] = useState("");
  const [paired, setPaired] = useState<Machine>();
  useEffect(() => void p.paired?.().then(setPaired, () => {}), []);
  const clean = cleanName(name, "");
  const go = () => {
    if (clean) p.onPair(clean);
  };
  return (
    <main class="remote-page">
      <h1>Pair this device</h1>
      {paired && (
        <Banner tone="info" title={pairedAlreadyText(paired.name)}>
          <div class="remote-actions">
            <Button variant="primary" onClick={() => p.onOpen?.(paired)}>
              Open {paired.name}
            </Button>
          </div>
        </Banner>
      )}
      <form onSubmit={(e) => (e.preventDefault(), go())}>
        <Input label="Name this device" value={name} onInput={setName} />
      </form>
      <div class="remote-actions">
        <Button variant="primary" disabledReason={clean ? undefined : "Enter a name"} onClick={go}>
          Pair
        </Button>
        <Button onClick={p.onCancel}>Cancel</Button>
      </div>
      {/* Before Pair, as the keys are kept where they are made. */}
      <HomeScreenHint />
      <p class="muted">{sealedText}</p>
    </main>
  );
}

/** onDone opens the paired machine, and rejects if it cannot. */
export function PairingView(p: { pairing: Pairing; onLeave: () => void; onDone: (id: string) => Promise<void> }) {
  const [state, setState] = useState<PairState>(p.pairing.state);
  const [unopened, setUnopened] = useState(false);
  useEffect(() => {
    const off = p.pairing.watch(setState);
    setState(p.pairing.state);
    return off;
  }, [p.pairing]);
  const open = (id: string) => p.onDone(id).then(() => setUnopened(false), () => setUnopened(true));
  useEffect(() => {
    if (state.step === "done") void open(state.id);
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
      return page("Creating keys...", <p>{passkeyText}</p>, <Button onClick={p.onLeave}>Cancel</Button>);
    case "code":
      return page(
        `Pair with ${state.machine}`,
        <CodeStep
          machine={state.machine}
          code={<SafetyCode code={state.code} />}
          sameName={state.sameName}
          onMatches={() => void p.pairing.matches()}
          onDoesNotMatch={() => void p.pairing.doesNotMatch()}
        />,
      );
    case "waiting":
      return page(
        `Waiting to be verified on ${state.machine}`,
        <p>{verifyThereText(state.machine)}</p>,
        <SafetyCode code={state.code} />,
        <div class="remote-actions">
          <Button onClick={p.onLeave}>Cancel</Button>
          <Button onClick={() => void p.pairing.doesNotMatch()}>It does not match</Button>
        </div>,
      );
    case "done":
      return page(
        `Paired with ${state.machine}`,
        unopened && <p>This page could not open {state.machine}. Go back and open it from your machines.</p>,
        <div class="remote-actions">
          <Button variant="primary" onClick={() => void open(state.id)}>
            Continue
          </Button>
          {unopened && back}
        </div>,
      );
    case "failed":
      return page(
        "Pairing failed",
        <p>{state.reason ?? linkFailed}</p>,
        back,
      );
    case "mismatch":
      return page("Pairing stopped", <p>The codes did not match. The new keys are deleted.</p>, back);
    case "mismatchAfterYes":
      return page(
        `Revoke this device on ${state.machine}`,
        <p>
          {state.machine} accepted this device before you said the codes did not match. On {state.machine}, run flockdeck remote revoke and choose {state.deviceName}.
        </p>,
        back,
      );
    case "wrongHost":
      return page(
        "This is not the machine you paired with",
        <p>Nothing was sent. Make a new link on your desktop with Pair a device or flockdeck remote pair, and open that one.</p>,
        back,
      );
    case "outdated":
      return page("Update this page to continue", <Button onClick={() => location.reload()}>Reload</Button>);
  }
}

/**
 * What the phone says once its code matched. The Pair a device dialog on the
 * machine has moved on to Verify by itself, and asks for the code shown here.
 */
export const verifyThereText = (machine: string) =>
  `On ${machine}, check that it shows this safety code, then choose Verify. If the dialog there was closed, choose Verify beside this device under Settings > Devices, or run flockdeck remote verify.`;

/**
 * Said while the keys are made, as the browser asks for the passkey then. One
 * cannot be added later, and without it this device cannot grant access.
 */
export const passkeyText = "Your browser may ask to save a passkey for Flockdeck. Save it: this device uses it to confirm it is you before it grants access to another device.";

/** What a link for a desktop this device is already paired with says, above Pair. */
export const pairedAlreadyText = (machine: string) =>
  `This device is already paired with ${machine}. Open it instead. Pair again only if ${machine} no longer lets this device in: pairing again replaces this device's keys for ${machine}.`;

/** A pairing link cut short, opened or pasted. */
export const incompleteLinkText = "That pairing link is incomplete. Copy all of it, or make a new one on your desktop with Pair a device.";

/** What a forget that did not happen says: the machine is still kept here. */
export const forgetFailedText = (name: string, e: unknown) => `${name} is still paired with this device. ${sentence(errorText(e, name))}`;

/**
 * Forgets a machine here, and ends its push subscription, so it can no longer
 * notify this browser. app is the open connection to it, if there is one.
 */
async function forgetMachine(remote: Remote, machine: { id: string; name: string }, app?: Controller): Promise<void> {
  const host = app?.store.get().conn.status === "connected" ? { unsubscribe: () => app.transport.call("push.unsubscribe", {}) } : undefined;
  await forgetPush(pushBrowser(), machine.id, localStorage, host);
  await remote.vault.forget(machine.id);
  // Drafts are kept by the machine's name, so another paired machine of the
  // same name keeps them.
  if (!(await remote.vault.machines()).some((m) => m.name === machine.name)) forgetDrafts(localStorage, machine.name);
}

/** onSwitch: a tap on another machine's notification opens that machine. */
function Connected({ remote, machine, onLeave, onSwitch }: { remote: Remote; machine: Machine; onLeave: () => void; onSwitch: (m: Machine) => void }) {
  const live = useMemo(() => {
    const trouble = createStore<{ is: Trouble }>({ is: undefined });
    const transport = createClient(
      remoteConnect(remote, machine, (is) => trouble.set({ is })),
      { backoff: machineBackoff(remote.secure.backoff(), () => trouble.get().is), remote: true },
    );
    return { trouble, app: new Controller(transport, localStorage, viewportOf(window), machine.name) };
  }, [machine.id]);
  useEffect(() => {
    const stop = retryOnReturn(window, () => live.app.transport.retryNow());
    return () => {
      stop();
      live.app.dispose();
      live.app.transport.close();
    };
  }, [live]);
  const grant = useMemo(() => granting(remote.secure, remote.vault, machine), [machine.id]);
  const { is } = useStore(live.trouble);
  const { conn, everConnected } = useSelect(live.app.store, (s) => ({ conn: s.conn, everConnected: s.everConnected }));
  const [asking, setAsking] = useState<{ title: string; text: string; action: string; run: () => void }>();
  const leave = () => {
    if (live.app.buffers.dirty().length === 0) onLeave();
    else setAsking({ title: "Leave this machine?", text: "Unsaved text will be lost.", action: "Leave", run: onLeave });
  };
  usePush(live.app, machine.id);
  useEffect(
    () =>
      onPushTap((t) => {
        if (tapIsFor(t, machine.id)) return;
        void remote.vault.machine(t.machine!).then((other) => {
          if (!other) return;
          if (live.app.buffers.dirty().length === 0) onSwitch(other);
          else setAsking({ title: `Open ${other.name}?`, text: `Unsaved text on ${machine.name} will be lost.`, action: "Open", run: () => onSwitch(other) });
        }, () => {});
      }),
    [],
  );
  const name = machine.name;
  // One that does not happen asks again, saying why.
  const askForget = (text: string): void =>
    setAsking({ title: `Forget ${name}?`, text, action: "Forget", run: () => void forgetMachine(remote, machine, live.app).then(onLeave, (e: unknown) => askForget(forgetFailedText(name, e))) });
  const forget = () => askForget("You will need a new pairing link.");
  const stop = is === "host_key";
  const [title, text] = stop
    ? ["This is not the machine you paired with", `The identity key of ${name} changed. Nothing was sent.`]
    : is === "pending"
      ? [`Waiting to be verified on ${name}`, "Verify it there under Settings > Devices, or run flockdeck remote verify."]
      : is || conn.status === "disconnected"
        ? unreachableText(name, undefined, is)
        : [`Connecting to ${name}...`, ""];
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
      {text && <p>{text}</p>}
      <div class="remote-actions">
        {!stop && retryHelps(is) && conn.status === "disconnected" && <Button onClick={() => live.app.transport.retryNow()}>Try again</Button>}
        {is === "version" && <Button onClick={() => location.reload()}>Reload</Button>}
        {stop && (
          // Its stored keys name a machine that has changed.
          <Button variant="danger" onClick={forget}>
            Forget this machine
          </Button>
        )}
        <Button onClick={leave}>{stop ? "Choose another machine" : conn.status === "connecting" ? "Cancel" : "Back"}</Button>
        <ForgetMachine machine={name} trouble={is} forget={forget} />
      </div>
    </main>
  );
  // On a phone the companion draws its own connecting and unreachable screens.
  const plain = (is === undefined || is === "relay" || is === "unreachable" || is === "refused" || is === "refused_long" || is === "limit" || is === "lapsed") && widthClass(viewportOf(window)) === "phone";
  if (!everConnected && !plain)
    return (
      <>
        {screen}
        {ask}
      </>
    );
  return (
    <App.Provider value={live.app}>
      <RemoteContext.Provider value={{ machineId: machine.id, leave, forget, trouble: is, granting: grant }}>
        <Adaptive />
        {/* Over the window, so unsaved text stays held beneath. */}
        {stop && <Over label={title}>{screen}</Over>}
        {ask}
      </RemoteContext.Provider>
    </App.Provider>
  );
}

/**
 * A screen over the live window, as a modal alert: what is under it is inert,
 * so neither Tab nor a screen reader reaches it, and the focus starts on the
 * first of its buttons.
 */
export function Over(p: { label: string; children: ComponentChildren }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current!;
    const under: Element[] = [];
    for (let at = el.previousElementSibling; at; at = at.previousElementSibling) if (!at.hasAttribute("inert")) under.push(at);
    for (const u of under) u.setAttribute("inert", "");
    [...el.querySelectorAll<HTMLElement>(focusable)].find(usable)?.focus();
    return () => under.forEach((u) => u.removeAttribute("inert"));
  }, []);
  return (
    <div ref={ref} class="remote-over" role="alertdialog" aria-modal="true" aria-label={p.label}>
      {p.children}
    </div>
  );
}
