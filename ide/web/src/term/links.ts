// Web addresses and file paths in a terminal's output. Ctrl+click (Cmd+click
// on a Mac) opens an address in a new browser tab, as in other terminals,
// and a path of the project in the editor.
import type { IBufferRange, ILinkHandler, Terminal } from "@xterm/xterm";
import { openLink } from "../app/links.ts";
import { visible } from "../app/text.ts";

/** Whether a link a program marks is one to open: a web address, never javascript:, data: or file:. */
export const opensAt = (uri: string) => /^https?:\/\//i.test(uri);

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

/**
 * The whole line row y (from 1) is part of, joined across the rows the
 * terminal wrapped it over, as a long address or path in a session's output
 * is, and the row it starts on (from 0).
 */
function wrappedLine(term: Terminal, y: number): { text: string; top: number } {
  const buf = term.buffer.active;
  let top = y - 1;
  while (top > 0 && buf.getLine(top)?.isWrapped) top--;
  let last = y - 1;
  while (buf.getLine(last + 1)?.isWrapped) last++;
  let text = "";
  for (let r = top; r <= last; r++) text += buf.getLine(r)?.translateToString(r === last) ?? "";
  return { text, top };
}

/** Where something found in a wrapped line is on the screen, or undefined when it is not on row y. */
function rangeOn(f: Found, top: number, cols: number, y: number): IBufferRange | undefined {
  const at = (i: number) => ({ x: (i % cols) + 1, y: top + Math.floor(i / cols) + 1 });
  const range = { start: at(f.start), end: at(f.end - 1) };
  return range.start.y <= y && y <= range.end.y ? range : undefined;
}

/**
 * How a click opens a link: with Ctrl, or Cmd on a Mac, or a plain tap on a
 * touch screen, which has neither key and nothing to select by dragging.
 */
export interface LinkClicks {
  mac: boolean;
  touch: boolean;
}

/** This device's way of opening a link. */
export const linkClicks = (mac: boolean): LinkClicks => ({ mac, touch: typeof window !== "undefined" && !!window.matchMedia?.("(pointer: coarse)")?.matches });

/** Whether a click is the one that opens a link. */
export const opens = (e: MouseEvent, c: LinkClicks) => c.touch || (c.mac ? e.metaKey : e.ctrlKey);

const hintFor = (c: LinkClicks, what: string) => (c.touch ? "Tap" : c.mac ? "Cmd+click" : "Ctrl+click") + " to open" + what;

const openTab = (url: string) => openLink(url);

/** Links the web addresses written as text, and handles those the program marks as links. */
export function watchLinks(term: Terminal, clicks: LinkClicks, open = openTab): { dispose(): void; handler: ILinkHandler } {
  const hint = hintFor(clicks, "");
  const provider = term.registerLinkProvider({
    provideLinks(y, done) {
      const { text, top } = wrappedLine(term, y);
      const found = urlsIn(text).flatMap((f) => {
        const range = rangeOn(f, top, term.cols, y);
        return range ? [{ ...f, range }] : [];
      });
      const links = found.map((f) => ({
        range: f.range,
        text: f.url,
        activate: (e: MouseEvent) => opens(e, clicks) && open(f.url),
        hover: (e: MouseEvent) => ((e.target as HTMLElement).title = hint),
        leave: (e: MouseEvent) => ((e.target as HTMLElement).title = ""),
      }));
      done(links.length ? links : undefined);
    },
  });
  // A program marks a link with any text it likes, which may read as another
  // address than the one it opens: the hint says where it goes.
  const handler: ILinkHandler = {
    activate: (e, uri) => {
      if (opens(e, clicks) && opensAt(uri)) open(uri);
    },
    hover: (e, uri) => ((e.target as HTMLElement).title = opensAt(uri) ? `${hint}: ${visible(uri)}` : "Not a web address, so it does not open"),
    leave: (e) => ((e.target as HTMLElement).title = ""),
  };
  return { dispose: () => provider.dispose(), handler };
}

export interface PathFound extends Found {
  path: string;
  line?: number;
  col?: number;
}

// A path with a file name that has an extension, such as src/a.ts, ./a.go,
// /home/me/p/a.py or C:\p\a.cs, then the line and column in the forms
// compilers print them: a.ts:12:5, a.ts(12,5), and Python's
// File "a.py", line 12. Not part of a web address. The suffix is an
// alternative with an empty one, not an optional group: JavaScript skips an
// optional group that matches empty text, and the lookahead's line with it.
const pathish =
  /(?<![\w/\\.:-])((?:[A-Za-z]:[\\/]|\.{1,2}[\\/]|[\\/])?(?:[\w@+-][\w@+.-]*[\\/])*[\w@+-][\w@+.-]*\.[A-Za-z0-9]+)(?::(\d+)(?::(\d+))?|\((\d+)(?:,\s*(\d+))?\)|(?=",\s*line (\d+))|)/g;

const num = (s: string | undefined) => (s ? Number(s) : undefined);

/** The file paths in a line of text, with the line and column after them. A path is given with forward slashes. */
export function pathsIn(line: string): PathFound[] {
  const urls = urlsIn(line);
  const found: PathFound[] = [];
  for (const m of line.matchAll(pathish)) {
    const start = m.index;
    if (urls.some((u) => start < u.end && start + m[0].length > u.start)) continue;
    const [text, path, line1, col1, line2, col2, line3] = m;
    found.push({ start, end: start + text.length, url: text, path: path!.replace(/\\/g, "/"), line: num(line1 ?? line2 ?? line3), col: num(col1 ?? col2) });
  }
  return found;
}

/**
 * Links the paths that resolve says are files, which give what opens them.
 * resolve is asked once per path a line has, as the pointer passes over it.
 */
export function watchFileLinks(term: Terminal, clicks: LinkClicks, resolve: (p: PathFound) => Promise<(() => void) | undefined>): { dispose(): void } {
  const hint = hintFor(clicks, clicks.touch ? "" : " in the editor");
  return term.registerLinkProvider({
    provideLinks(y, done) {
      const { text, top } = wrappedLine(term, y);
      const on = pathsIn(text).flatMap((f) => {
        const range = rangeOn(f, top, term.cols, y);
        return range ? [{ f, range }] : [];
      });
      void Promise.all(on.map(async ({ f, range }) => ({ f, range, open: await resolve(f).catch(() => undefined) }))).then((all) => {
        const links = all.flatMap(({ f, range, open }) =>
          open
            ? [
                {
                  range,
                  text: f.url,
                  activate: (e: MouseEvent) => opens(e, clicks) && open(),
                  hover: (e: MouseEvent) => ((e.target as HTMLElement).title = hint),
                  leave: (e: MouseEvent) => ((e.target as HTMLElement).title = ""),
                },
              ]
            : [],
        );
        done(links.length ? links : undefined);
      });
    },
  });
}
