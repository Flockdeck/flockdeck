// Typing a prompt into a Claude session, as the user would.
import type { Session } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { heldTerminal } from "../term/terminals.ts";

/**
 * The text, then Enter on its own so it is not read as part of a paste. Every
 * control character but tab and line breaks is dropped, so text from a diff or
 * a file name reaches the prompt as text: it cannot end the paste early or
 * press a key.
 */
export function sayData(text: string, bracketedPaste: boolean): [string, string] {
  const clean = text.replace(/\r?\n/g, "\n").replace(/[\x00-\x08\x0b-\x1f\x7f-\x9f]/g, "").replace(/\n/g, "\r");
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

/**
 * Types text into the session and presses Enter. Claude's prompt always asks
 * for bracketed paste; a terminal this window holds says so for itself.
 */
export async function say(app: Controller, s: Session, text: string): Promise<void> {
  const why = whyNotSay(s);
  if (why) throw new Error(`${why}.`);
  const bracketed = heldTerminal(app, s.termId!)?.term.modes.bracketedPasteMode ?? true;
  for (const data of sayData(text, bracketed)) await app.transport.call("term.input", { id: s.termId!, data });
}
