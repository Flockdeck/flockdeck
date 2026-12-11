// Web addresses in a terminal's output, which Ctrl+click (Cmd+click on a
// Mac) opens in a new browser tab, as in other terminals.
import type { IBufferRange, ILinkHandler, Terminal } from "@xterm/xterm";

export interface Found {
  /** Columns from 0, end not included. */
  start: number;
  end: number;
  url: string;
}

// Up to the first space or quote; brackets and closing punctuation are
// trimmed after, so "(see https://x.y/z)." gives https://x.y/z.
const address = /\bhttps?:\/\/[^\s"'<>`]+/g;

/** The web addresses in a line of text. */
export function urlsIn(line: string): Found[] {
  const found: Found[] = [];
  for (const m of line.matchAll(address)) {
    let url = m[0];
    while (/[.,;:!?)\]}]$/.test(url)) {
      const last = url.at(-1)!;
      const opener = { ")": "(", "]": "[", "}": "{" }[last];
      // A closing bracket stays when the address opened it, as in a wiki path.
      if (opener && url.split(opener).length > url.split(last).length - 1) break;
      url = url.slice(0, -1);
    }
    found.push({ start: m.index, end: m.index + url.length, url });
  }
  return found;
}

/** A web address over one or more rows: x and row from 0, end x included. */
export interface Spanned {
  url: string;
  start: { x: number; row: number };
  end: { x: number; row: number };
}

/**
 * The web addresses in rows that are one line wrapped at cols, as a long
 * address in a session's output is: each is found whole and placed on the
 * rows it covers.
 */
export function urlsInRows(rows: string[], cols: number): Spanned[] {
  const at = (i: number) => ({ x: i % cols, row: Math.floor(i / cols) });
  return urlsIn(rows.join("")).map((f) => ({ url: f.url, start: at(f.start), end: at(f.end - 1) }));
}

/** Whether a click is the one that opens a link: with Ctrl, or Cmd on a Mac. */
export const opens = (e: MouseEvent, mac: boolean) => (mac ? e.metaKey : e.ctrlKey);

const openTab = (url: string) => void window.open(url, "_blank", "noopener,noreferrer");

/** Links the web addresses written as text, and handles those the program marks as links. */
export function watchLinks(term: Terminal, mac: boolean, open = openTab): { dispose(): void; handler: ILinkHandler } {
  const hint = mac ? "Cmd+click to open" : "Ctrl+click to open";
  const provider = term.registerLinkProvider({
    provideLinks(y, done) {
      // The whole line row y is part of, across the rows the terminal wrapped it over.
      const buf = term.buffer.active;
      let top = y - 1;
      while (top > 0 && buf.getLine(top)?.isWrapped) top--;
      let last = y - 1;
      while (buf.getLine(last + 1)?.isWrapped) last++;
      const rows: string[] = [];
      for (let r = top; r <= last; r++) rows.push(buf.getLine(r)?.translateToString(r === last) ?? "");
      const found = urlsInRows(rows, term.cols).filter((f) => top + f.start.row <= y - 1 && y - 1 <= top + f.end.row);
      const links = found.map((f) => {
        const range: IBufferRange = { start: { x: f.start.x + 1, y: top + f.start.row + 1 }, end: { x: f.end.x + 1, y: top + f.end.row + 1 } };
        return {
          range,
          text: f.url,
          activate: (e: MouseEvent) => opens(e, mac) && open(f.url),
          hover: (e: MouseEvent) => ((e.target as HTMLElement).title = hint),
          leave: (e: MouseEvent) => ((e.target as HTMLElement).title = ""),
        };
      });
      done(links.length ? links : undefined);
    },
  });
  const handler: ILinkHandler = {
    activate: (e, uri) => {
      if (opens(e, mac) && /^https?:\/\//.test(uri)) open(uri);
    },
    hover: (e) => ((e.target as HTMLElement).title = hint),
    leave: (e) => ((e.target as HTMLElement).title = ""),
  };
  return { dispose: () => provider.dispose(), handler };
}
