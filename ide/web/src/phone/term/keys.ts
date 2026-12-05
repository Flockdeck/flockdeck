// What the phone's key row and say field send, as a keyboard would.

export const keys = [
  { label: "Esc", name: "Escape", data: "\x1b" },
  { label: "Tab", name: "Tab", data: "\t" },
  { label: "⇧Tab", name: "Shift Tab", data: "\x1b[Z" },
  { label: "↑", name: "Up", data: "\x1b[A" },
  { label: "↓", name: "Down", data: "\x1b[B" },
  { label: "←", name: "Left", data: "\x1b[D" },
  { label: "→", name: "Right", data: "\x1b[C" },
  { label: "⏎", name: "Enter", data: "\r" },
  { label: "^C", name: "Control C", data: "\x03" },
] as const;

/** An arrow is sent in the form the program in the terminal asked for. */
export const keyData = (data: string, applicationCursor: boolean): string =>
  applicationCursor && /^\x1b\[[ABCD]$/.test(data) ? "\x1bO" + data[2] : data;

/**
 * The text of the say field, then Enter on its own so it is not read as part
 * of a paste. A pasted end marker in the text cannot close the paste early.
 */
export function sayData(text: string, bracketedPaste: boolean): [string, string] {
  const clean = text.replace(/\x1b\[20[01]~/g, "").replace(/\r?\n/g, "\r");
  return [bracketedPaste ? `\x1b[200~${clean}\x1b[201~` : clean, "\r"];
}

export const textSizes = [12, 14, 16, 18];
export const nextSize = (now: number): number => textSizes[(textSizes.indexOf(now) + 1) % textSizes.length]!;

/** Claude's two long choices, shortened to fit a button (p-keys). */
export const shortChoice = (label: string): string =>
  label.replace(/Yes, allow all edits during this session.*$/, "Yes, all edits this session").replace(/No, and tell Claude what to do differently.*$/, "No (esc)");
