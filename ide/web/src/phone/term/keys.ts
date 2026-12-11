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
  // Enter (a carriage return) sends Claude's prompt. A line feed, which is
  // Ctrl+J, starts a new line in it instead: Claude Code's interactive mode
  // docs list Ctrl+J for multiline input, working "in any terminal without
  // configuration". Unlike "\" then Enter, it does not depend on what is
  // before the cursor, and unlike a pasted line break it works whether or not
  // the program asked for bracketed paste.
  { label: "⇧⏎", name: "New line", data: "\n" },
  { label: "⌫", name: "Backspace", data: "\x7f" },
  { label: "^C", name: "Control C", data: "\x03" },
] as const;

/**
 * What a key sends with Ctrl held, as a terminal keyboard sends it: Ctrl+C is
 * \x03. Undefined for a character with no control code.
 */
export function withCtrl(char: string): string | undefined {
  if (char === " ") return "\x00";
  if (char === "?") return "\x7f";
  const upper = char.toUpperCase();
  const code = upper.charCodeAt(0);
  return upper.length === 1 && code >= 0x40 && code <= 0x5f ? String.fromCharCode(code - 0x40) : undefined;
}

/** The one character typed into a field that went from before to after, if that is all that changed. */
export function typedChar(before: string, after: string): string | undefined {
  if (after.length !== before.length + 1) return undefined;
  let i = 0;
  while (i < before.length && before[i] === after[i]) i++;
  return after.slice(0, i) + after.slice(i + 1) === before ? after[i] : undefined;
}

/** An arrow is sent in the form the program in the terminal asked for. */
export const keyData = (data: string, applicationCursor: boolean): string =>
  applicationCursor && /^\x1b\[[ABCD]$/.test(data) ? "\x1bO" + data[2] : data;

export const textSizes = [12, 14, 16, 18];
export const nextSize = (now: number): number => textSizes[(textSizes.indexOf(now) + 1) % textSizes.length]!;

/** Claude's two long choices, shortened to fit a button. */
export const shortChoice = (label: string): string =>
  label.replace(/Yes, allow all edits during this session.*$/, "Yes, all edits this session").replace(/No, and tell Claude what to do differently.*$/, "No (esc)");
