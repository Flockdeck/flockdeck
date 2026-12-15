// Typing a prompt into a Claude session, as the user would.
import type { Session } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { heldTerminal } from "../term/held.ts";
import { pastable } from "../term/paste.ts";

/**
 * The text, then Enter on its own so it is not read as part of a paste. The
 * text is pastable, so text from a diff or a file name reaches the prompt as
 * text: it cannot end the paste early or press a key.
 */
export function sayData(text: string, bracketedPaste: boolean): [string, string] {
  const clean = pastable(text);
  return [bracketedPaste ? `\x1b[200~${clean}\x1b[201~` : clean, "\r"];
}

/** Why a prompt cannot be typed into the session now, if it cannot. */
export function whyNotSay(s: Session): string | undefined {
  if (s.state === "exited" || !s.termId) return `${s.name} is not running`;
  if (s.state === "starting") return `${s.name} is still starting`;
  // Typing would answer the question.
  if (s.state === "waiting" && s.waitingFor) return `${s.name} is waiting for an answer. Answer it first`;
  return undefined;
}

/** The text reached the prompt and its Enter did not, so sending it again would type it twice. */
export class TypedNotSent extends Error {
  // Why Enter failed is the host's affair; what to do is the same.
  constructor() {
    super("The text was typed, but Enter did not reach the session. Press Enter there to send it.");
  }
}

/** Types a prompt with input, then presses Enter. Throws TypedNotSent when only the text got through. */
export async function typePrompt(input: (data: string) => Promise<unknown>, text: string, bracketedPaste: boolean): Promise<void> {
  const [body, enter] = sayData(text, bracketedPaste);
  await input(body);
  try {
    await input(enter);
  } catch {
    throw new TypedNotSent();
  }
}

/**
 * Types text into the session and presses Enter. Claude's prompt always asks
 * for bracketed paste; a terminal this window holds says so for itself.
 */
export async function say(app: Controller, s: Session, text: string): Promise<void> {
  const why = whyNotSay(s);
  if (why) throw new Error(`${why}.`);
  const held = heldTerminal(app, s.termId!);
  // Typing from this window makes it the one that sizes the terminal.
  held?.takeSize();
  const bracketed = held?.term.modes.bracketedPasteMode ?? true;
  await typePrompt((data) => app.transport.call("term.input", { id: s.termId!, data }), text, bracketed);
}
