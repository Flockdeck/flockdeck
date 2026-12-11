// The CLI itself, with a row of keys and a field to type in.
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import type { Session } from "../../../../proto/ts/proto.ts";
import { useApp, useAppPick, useEpoch } from "../../app/ctx.ts";
import { Button, Placeholder } from "../../controls/index.ts";
import { attachToSession, restart } from "../../sessions/actions.ts";
import { imageTypes } from "../../sessions/model.ts";
import type { Held } from "../../term/held.ts";
import { terminal } from "../../term/terminals.ts";
import { sizedElsewhereText } from "../../term/fit.ts";
import { keyData, keys, nextSize, shortChoice, textSizes } from "./keys.ts";
import { TypedNotSent, typePrompt } from "../../sessions/say.ts";
import "../cards/cards.css";
import { dialogChoices, openCount, type DialogChoice } from "../cards/model.ts";

const sizeKey = "flockdeck.phone.textSize";

export function PhoneTerminal(p: { session: Session }) {
  const app = useApp();
  const { conn, everConnected, requests } = useAppPick("conn", "everConnected", "requests");
  const box = useRef<HTMLDivElement>(null);
  const held = useRef<Held>(undefined);
  const picker = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string>();
  const [elsewhere, setElsewhere] = useState(false);
  const [text, setText] = useState("");
  const [size, setSize] = useState(() => {
    const kept = Number(app.storage.getItem(sizeKey));
    return textSizes.includes(kept) ? kept : textSizes[0]!;
  });
  const id = p.session.termId;
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected || !id) return;
    const t = terminal(app, id, "claude");
    held.current = t;
    t.setFontSize(size);
    const off = t.onError(setError);
    const offSized = t.onSizedElsewhere(setElsewhere);
    const unmount = t.mount(box.current!);
    return () => {
      held.current = undefined;
      off();
      offSized();
      unmount();
    };
  }, [id, epoch, everConnected]);

  // One PTY has one size, set by the last window to type.
  const input = (data: string) => {
    held.current?.takeSize();
    return app.transport.call("term.input", { id: id!, data });
  };
  const write = async (data: string) => {
    if (!held.current || !id) return;
    setError(undefined);
    await input(data).catch((e: Error) => setError(e.message));
  };

  // With no card to answer, the dialog's own choices are offered as buttons
  // that press its keys.
  const asking = p.session.state === "waiting" && p.session.waitingFor === "permission" && openCount(requests, p.session.id) === 0;
  const timedOut = requests.filter((r) => r.sessionId === p.session.id).at(-1)?.outcome === "timedOut";
  const [choices, setChoices] = useState<DialogChoice[]>([]);
  const dialog = () => {
    const t = held.current;
    if (!t) return [];
    const b = t.term.buffer.active;
    const lines: string[] = [];
    // A choice that wrapped at the phone's width is one line again.
    for (let y = 0; y < t.term.rows; y++) {
      const line = b.getLine(b.baseY + y);
      const wraps = b.getLine(b.baseY + y + 1)?.isWrapped === true;
      const text = line?.translateToString(!wraps) ?? "";
      if (line?.isWrapped && lines.length > 0) lines[lines.length - 1] += text;
      else lines.push(text);
    }
    return dialogChoices(lines);
  };
  useEffect(() => {
    const t = held.current;
    if (!asking || !t) return setChoices([]);
    setChoices(dialog());
    const off = t.term.onWriteParsed(() => setChoices(dialog()));
    return () => off.dispose();
  }, [asking, id, epoch, everConnected]);

  const online = conn.status === "connected";
  const [sending, setSending] = useState(false);
  const send = async () => {
    if (!text || !online || sending || !held.current || !id) return;
    setError(undefined);
    setSending(true);
    try {
      await typePrompt(input, text, held.current.term.modes.bracketedPasteMode);
      setText("");
    } catch (e) {
      if (e instanceof TypedNotSent) setText("");
      setError((e as Error).message);
    } finally {
      setSending(false);
    }
  };

  return (
    <div class="phone-term">
      {error && <Placeholder>{error}</Placeholder>}
      {asking && timedOut && <p class="phone-term-expired">The card timed out after 10 minutes. Claude is still asking here.</p>}
      {p.session.state === "exited" && id && !app.watchOnly && (
        <div class="phone-term-ended">
          <span>This session has exited.</span>
          <Button onClick={() => restart(app, p.session)}>Resume</Button>
        </div>
      )}
      {id ? (
        <>
          <div class="phone-term-box" data-terminal={id} ref={box} />
          {elsewhere && <p class="term-sized muted">{sizedElsewhereText(!app.watchOnly)}</p>}
        </>
      ) : (
        // A session kept across a host restart has no process until resumed,
        // and nothing to type into.
        <div class="phone-term-ended">
          <span>This session is not running. The conversation is saved.</span>
          {!app.watchOnly && <Button onClick={() => restart(app, p.session)}>Resume</Button>}
        </div>
      )}
      {!app.watchOnly && id && (
        <>
          {asking && choices.length > 0 && (
            <div class="phone-term-dialog" role="group" aria-label="Claude's choices">
              {choices.map((c, i) => (
                <Button
                  key={c.key}
                  variant={i === 0 ? "primary" : "secondary"}
                  disabledReason={online ? undefined : "Not connected"}
                  // The screen is read again, so a dialog that has gone takes no key.
                  onClick={() => dialog().some((x) => x.label === c.label) && void write(c.key)}
                >
                  {shortChoice(c.label)}
                </Button>
              ))}
            </div>
          )}
          <div class="phone-keys" role="group" aria-label="Keys">
            {keys.map((k) => (
              <button
                key={k.name}
                type="button"
                aria-label={k.name}
                disabled={!online}
                // The on-screen keyboard stays as it was.
                onPointerDown={(e) => e.preventDefault()}
                onClick={() => void write(keyData(k.data, held.current?.term.modes.applicationCursorKeysMode ?? false))}
              >
                {k.label}
              </button>
            ))}
          </div>
          <form class="phone-say" onSubmit={(e) => (e.preventDefault(), void send())}>
            {/* A text area keeps the lines of what is pasted; Enter still sends. */}
            <textarea
              class="input"
              rows={1}
              aria-label="Type to Claude"
              placeholder="Type to Claude"
              enterkeyhint="send"
              autocapitalize="off"
              autocomplete="off"
              spellcheck={false}
              {...{ autocorrect: "off" }}
              value={text}
              onInput={(e) => setText(e.currentTarget.value)}
              onKeyDown={(e) => {
                if (e.key !== "Enter" || e.shiftKey || e.isComposing) return;
                e.preventDefault();
                void send();
              }}
            />
            <Button submit variant="primary" disabled={!text || !online} busyLabel={sending ? "Sending..." : undefined}>
              Send
            </Button>
          </form>
        </>
      )}
      <div class="phone-term-tools">
        <Button
          variant="link"
          onClick={() => {
            const next = nextSize(size);
            setSize(next);
            app.storage.setItem(sizeKey, String(next));
            held.current?.setFontSize(next);
          }}
        >
          Text size
        </Button>
        {!app.watchOnly && id && (
          <>
            <Button variant="link" onClick={() => picker.current?.click()}>
              Attach photo
            </Button>
            <input
              ref={picker}
              type="file"
              hidden
              accept={imageTypes.join(",")}
              onChange={(e) => {
                const file = e.currentTarget.files?.[0];
                e.currentTarget.value = "";
                if (file) void attachToSession(app, p.session, file);
              }}
            />
          </>
        )}
      </div>
    </div>
  );
}
