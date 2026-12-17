// What goes with a session's terminal on the phone: Claude's choices, the key
// row, the field to type in and the tools.
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Session } from "../../../../proto/ts/proto.ts";
import { copyOrSay } from "../../app/bits.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button, Status } from "../../controls/index.ts";
import { useSessionAttach } from "../../sessions/images.ts";
import { imageTypes, queueHelps } from "../../sessions/model.ts";
import { TypedNotSent, typePrompt } from "../../sessions/say.ts";
import { queuePrompt } from "../../sessions/actions.ts";
import { QueuedLine } from "../../sessions/Queue.tsx";
import type { Held } from "../../term/held.ts";
import { dialogChoices, type DialogChoice } from "../cards/model.ts";
import { Find } from "./Find.tsx";
import { PhoneNav } from "../app/navContext.ts";
import { draftKey, useDraft } from "../../app/draft.ts";
import { keyData, keys, nextSize, shortChoice, textSizes, typedChar, withCtrl } from "./keys.ts";
import { errorText } from "../../app/errors.ts";
import { useOneAtATime } from "../../app/action.ts";

const sizeKey = "flockdeck.phone.textSize";

/** The parts of a held terminal (term/held.ts) the phone's controls use. */
export interface PhoneTerm extends Pick<Held, "find" | "onMatches" | "selectByTouch"> {
  /** Sizes the PTY to this window, as typing in it does. */
  takeSize(): void;
  setFontSize(px: number): void;
  term: {
    rows: number;
    modes: { bracketedPasteMode: boolean; applicationCursorKeysMode: boolean };
    buffer: {
      active: {
        baseY: number;
        viewportY: number;
        getLine(y: number): { isWrapped: boolean; translateToString(trimRight?: boolean): string } | undefined;
      };
    };
    onWriteParsed(listener: () => void): { dispose(): void };
    onScroll(listener: (y: number) => void): { dispose(): void };
    scrollToBottom(): void;
    onSelectionChange(listener: () => void): { dispose(): void };
    getSelection(): string;
  };
}

export function Controls(p: {
  t: PhoneTerm;
  session: Session;
  /** Claude shows a permission dialog that no card answers. */
  asking: boolean;
  send: (data: string) => Promise<unknown>;
  onError: (message: string | undefined) => void;
  /** The session's own tools, in the same row so that they take no line of their own. */
  tools?: ComponentChildren;
}) {
  const app = useApp();
  const nav = useContext(PhoneNav);
  const photo = useSessionAttach();
  const { conn } = useAppPick("conn");
  const { t } = p;
  const picker = useRef<HTMLInputElement>(null);
  const [text, setText] = useDraft(app.storage, draftKey(app.machine, `session.${p.session.id}`));
  // Ctrl stays on for the next character typed in the field.
  const [ctrl, setCtrl] = useState(false);
  const [finding, setFinding] = useState(false);
  // Escape in Find gives the focus back to Find, the first of the tools.
  const tools = useRef<HTMLDivElement>(null);
  const closeFind = () => (setFinding(false), tools.current?.querySelector("button")?.focus());
  const [selecting, setSelecting] = useState(false);
  const [selection, setSelection] = useState("");
  // What Copy or Text size did, said in the tools' status until the next.
  const [note, setNote] = useState<string>();
  useEffect(() => {
    if (!selecting) return;
    t.selectByTouch(true);
    setSelection(t.term.getSelection());
    const off = t.term.onSelectionChange(() => {
      setSelection(t.term.getSelection());
      setNote(undefined);
    });
    // The terminal is also the desktop's, where a drag scrolls.
    return () => {
      off.dispose();
      t.selectByTouch(false);
    };
  }, [selecting, t]);
  const copy = () => void copyOrSay(selection, setNote).then((ok) => ok && setNote("Copied."));
  const [size, setSize] = useState(() => {
    const kept = Number(app.storage.getItem(sizeKey));
    return textSizes.includes(kept) ? kept : textSizes[0]!;
  });
  useEffect(() => t.setFontSize(size), [t]);

  // One PTY has one size, set by the last window to type. What was typed is
  // answered at the bottom, so the terminal goes there.
  const input = (data: string) => {
    t.takeSize();
    t.term.scrollToBottom();
    return p.send(data);
  };
  const write = async (data: string) => {
    p.onError(undefined);
    await input(data).catch((e: unknown) => p.onError(errorText(e, app.machine)));
  };

  // The dialog's own choices are offered as buttons that press its keys.
  const [choices, setChoices] = useState<DialogChoice[]>([]);
  const dialog = () => {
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
    if (!p.asking) return setChoices([]);
    setChoices(dialog());
    const off = t.term.onWriteParsed(() => setChoices(dialog()));
    return () => off.dispose();
  }, [p.asking, t]);

  const online = conn.status === "connected";
  const [sending, setSending] = useState(false);
  // One prompt goes at a time, though a second tap comes before Send shows it is sending.
  const once = useOneAtATime();
  // Queueing takes a round trip; on a slow link it says so, and nothing else goes meanwhile.
  const [queueing, setQueueing] = useState(false);
  const queue = () =>
    void once(() => {
      setQueueing(true);
      return queuePrompt(app, p.session, text)
        .then((ok) => ok && setText(""))
        .finally(() => setQueueing(false));
    });
  const send = () =>
    once(async () => {
      if (!text || !online || sending || queueing) return;
      p.onError(undefined);
      setSending(true);
      const said = text;
      // What was typed while it went stays.
      const gone = () => setText((now) => (now.startsWith(said) ? now.slice(said.length) : now));
      try {
        await typePrompt(input, said, t.term.modes.bracketedPasteMode);
        gone();
      } catch (e) {
        if (e instanceof TypedNotSent) gone();
        p.onError(errorText(e, app.machine));
      } finally {
        setSending(false);
      }
    });

  return (
    <>
      {!app.watchOnly && (
        <>
          {p.asking && choices.length > 0 && (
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
            <button
              type="button"
              class="phone-key-ctrl"
              aria-pressed={ctrl}
              disabled={!online}
              onPointerDown={(e) => e.preventDefault()}
              onClick={() => setCtrl(!ctrl)}
            >
              Ctrl
            </button>
            {keys.map((k) => (
              <button
                key={k.name}
                type="button"
                aria-label={k.name}
                disabled={!online}
                // The on-screen keyboard stays as it was.
                onPointerDown={(e) => e.preventDefault()}
                onClick={() => void write(keyData(k.data, t.term.modes.applicationCursorKeysMode))}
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
              onInput={(e) => {
                const typed = ctrl ? typedChar(text, e.currentTarget.value) : undefined;
                const code = typed === undefined ? undefined : withCtrl(typed);
                if (typed !== undefined) setCtrl(false);
                if (code === undefined) return setText(e.currentTarget.value);
                // The key goes to Claude, not into the field.
                e.currentTarget.value = text;
                void write(code);
              }}
              onKeyDown={(e) => {
                if (e.key !== "Enter" || e.shiftKey || e.isComposing) return;
                e.preventDefault();
                void send();
              }}
            />
            {/* While Claude works or asks, what is typed can wait for its prompt. One is queued at a time. */}
            {queueHelps(p.session) && (
              <Button disabledReason={!online ? "Not connected" : !text.trim() ? "Type what to queue" : sending ? "Sending..." : undefined} busyLabel={queueing ? "Queueing..." : undefined} onClick={queue}>
                {p.session.queued ? "Replace queued" : "Queue"}
              </Button>
            )}
            <Button submit variant="primary" disabledReason={!online ? "Not connected" : !text ? "Type what to send" : queueing ? "Queueing..." : undefined} busyLabel={sending ? "Sending..." : undefined}>
              Send
            </Button>
          </form>
          {/* A tooltip is not seen on a touch screen, so what Queue does is said once it is offered, until one is queued. */}
          {queueHelps(p.session) && !p.session.queued && <p class="muted">{queueText}</p>}
          <QueuedLine session={p.session} />
        </>
      )}
      {finding && (
        <Find
          t={t}
          onClose={closeFind}
          session={p.session}
          // Read over Start's Earlier list; Open session there comes back.
          open={(find) => nav?.set({ tab: "start", screen: { kind: "conversation", projectId: p.session.projectId, conversationId: p.session.conversationId, title: p.session.name, find } })}
        />
      )}
      <div class="phone-term-tools" ref={tools}>
        <Button variant="link" pressed={finding} onClick={() => setFinding(!finding)}>
          Find
        </Button>
        {/* A drag scrolls the terminal, or with Select on, selects its text. */}
        <Button variant="link" pressed={selecting} onClick={() => setSelecting(!selecting)}>
          Select
        </Button>
        {selecting && (
          <Button variant="link" disabledReason={selection ? undefined : "Drag over the text to select it"} onClick={copy}>
            Copy
          </Button>
        )}
        <Button
          variant="link"
          onClick={() => {
            const next = nextSize(size);
            setSize(next);
            app.storage.setItem(sizeKey, String(next));
            t.setFontSize(next);
            setNote(`Text size ${next} px.`);
          }}
        >
          Text size
        </Button>
        <Status as="span" class="muted" text={note || undefined} />
        {!app.watchOnly && (
          <>
            <Button variant="link" busyLabel={photo.attaching ? "Uploading..." : undefined} onClick={() => picker.current?.click()}>
              Attach photos
            </Button>
            <input
              ref={picker}
              type="file"
              hidden
              multiple
              accept={imageTypes.join(",")}
              onChange={(e) => {
                const files = [...(e.currentTarget.files ?? [])];
                e.currentTarget.value = "";
                photo.attach(p.session, files);
              }}
            />
          </>
        )}
        {p.tools}
      </div>
    </>
  );
}

/** What Queue does, said beside it on the phone. */
export const queueText = "Queue sends what you typed once Claude waits at its prompt, not while it works.";
