// A terminal's colours, kept apart from the xterm.js code, which loads only
// when a terminal first shows.
import type { ITheme } from "@xterm/xterm";

/**
 * The terminal's colours, from the window's: its background and text, and
 * the colours programs ask for by name taken from those the editor uses for
 * errors, success, warnings, links and comments.
 */
export function terminalTheme(token: (name: string) => string, background: "--tty" | "--ed"): ITheme {
  return {
    background: token(background),
    foreground: token("--term"),
    cursor: token("--tx"),
    selectionBackground: token("--sel"),
    red: token("--bad"),
    green: token("--ok"),
    yellow: token("--y"),
    blue: token("--bl"),
    brightBlue: token("--lk"),
    brightBlack: token("--com"),
    white: token("--term"),
    brightWhite: token("--tx"),
  };
}
