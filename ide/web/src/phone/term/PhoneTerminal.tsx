// The CLI itself, with a row of keys and a field to type in.
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import type { Session } from "../../../../proto/ts/proto.ts";
import { useApp, useAppPick, useEpoch } from "../../app/ctx.ts";
import { Button, Placeholder } from "../../controls/index.ts";
import { end, pin, rename, restart, sendEscape, whyNoAttach, endLabel, whyNoInterrupt } from "../../sessions/actions.ts";
import { resumingText } from "../../sessions/model.ts";
import type { Held } from "../../term/held.ts";
import { terminal } from "../../term/terminals.ts";
import { SizedElsewhere } from "../../term/SizedElsewhere.tsx";
import "../cards/cards.css";
import { openCount } from "../cards/count.ts";
import { Controls } from "./Controls.tsx";
import { Latest } from "../../term/Latest.tsx";
import { OwnerButton } from "../../app/owner.tsx";
import { announce } from "../../app/spoken.ts";

/** notice: what goes between the terminal and its keys, such as the way to a card that arrived. */
export function PhoneTerminal(p: { session: Session; notice?: ComponentChildren }) {
  const app = useApp();
  const { conn, everConnected, requests } = useAppPick("conn", "everConnected", "requests");
  const box = useRef<HTMLDivElement>(null);
  const [held, setHeld] = useState<Held>();
  const [error, setError] = useState<string>();
  // Shown above the terminal, far from the key or Send that failed: a screen reader is told it too.
  const fail = (e: string | undefined) => {
    setError(e);
    if (e) announce(e);
  };
  const [elsewhere, setElsewhere] = useState(false);
  const id = p.session.termId;
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected || !id) return;
    const t = terminal(app, id, "claude");
    setHeld(t);
    const off = t.onError(fail);
    const offSized = t.onSizedElsewhere(setElsewhere);
    const unmount = t.mount(box.current!);
    return () => {
      setHeld(undefined);
      off();
      offSized();
      unmount();
    };
  }, [id, epoch, everConnected]);

  // With no card to answer, the controls offer the dialog's own choices.
  const asking = p.session.state === "waiting" && p.session.waitingFor === "permission" && openCount(requests, p.session.id) === 0;
  const timedOut = requests.filter((r) => r.sessionId === p.session.id).at(-1)?.outcome === "timedOut";
  const sessionTools = !app.watchOnly && (
    <>
      {/* The desk's Interrupt: Esc to Claude, which stops its turn, dimmed as there while Claude is not working. */}
      {!whyNoAttach(p.session) && (
        <OwnerButton variant="link" disabledReason={whyNoInterrupt(p.session)} onClick={() => void sendEscape(app, p.session)}>
          Interrupt
        </OwnerButton>
      )}
      <OwnerButton variant="link" onClick={() => rename(app, p.session)}>
        Rename...
      </OwnerButton>
      <OwnerButton variant="link" onClick={() => pin(app, p.session)}>
        {p.session.pinned ? "Unpin" : "Pin to top"}
      </OwnerButton>
      <OwnerButton variant="link" onClick={() => end(app, p.session)}>
        {endLabel(p.session)}
      </OwnerButton>
    </>
  );

  return (
    <div class="phone-term">
      {error && <Placeholder>{error}</Placeholder>}
      {asking && timedOut && <p class="phone-term-expired">The card timed out after 10 minutes. Claude is still asking here.</p>}
      {p.session.state === "exited" && id && !p.session.resuming && !app.watchOnly && (
        <div class="phone-term-ended">
          <span>Claude exited. The conversation is saved.</span>
          <Button onClick={() => restart(app, p.session)}>Resume</Button>
        </div>
      )}
      {id ? (
        <>
          <div class="phone-term-screen">
            <div class="phone-term-box" data-terminal={id} ref={box} />
            {held && <Latest term={held.term} />}
          </div>
          {elsewhere && <SizedElsewhere held={held} canType={!app.readOnly} />}
        </>
      ) : (
        // A session kept across a host restart has no process until the host
        // starts it again, or, when it does not, until resumed, and nothing to
        // type into.
        <div class="phone-term-ended">
          <span>{p.session.resuming ? resumingText : "This session is not running. The conversation is saved."}</span>
          {!app.watchOnly && !p.session.resuming && <Button onClick={() => restart(app, p.session)}>Resume</Button>}
        </div>
      )}
      {p.notice}
      {held && id ? (
        <Controls
          t={held}
          session={p.session}
          asking={asking}
          send={(data) => app.transport.call("term.input", { id, data })}
          onError={fail}
          tools={sessionTools}
        />
      ) : (
        sessionTools && <div class="phone-term-tools">{sessionTools}</div>
      )}
    </div>
  );
}
