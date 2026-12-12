// Release notes as a tree to draw, read from the Markdown docs/releases
// holds: headings, paragraphs, bulleted lists, `code`, **strong** and links.
// Nothing in the text becomes markup: raw HTML stays text, and a link is one
// only to an https address.

export type Inline = { kind: "text" | "code" | "strong"; text: string } | { kind: "link"; text: string; href: string };

export type Block = { kind: "heading"; level: 1 | 2 | 3; text: Inline[] } | { kind: "paragraph"; text: Inline[] } | { kind: "list"; items: Inline[][] };

/** The blocks of Markdown text, in order. */
export function parse(markdown: string): Block[] {
  const blocks: Block[] = [];
  let para: string[] = [];
  let items: string[] | undefined;
  const flush = () => {
    if (para.length) blocks.push({ kind: "paragraph", text: inline(para.join(" ")) });
    if (items) blocks.push({ kind: "list", items: items.map(inline) });
    para = [];
    items = undefined;
  };
  for (const raw of markdown.replace(/\r\n?/g, "\n").split("\n")) {
    const line = raw.trimEnd();
    const heading = /^(#{1,3})\s+(.*)$/.exec(line);
    const item = /^[-*]\s+(.*)$/.exec(line);
    if (line.trim() === "") flush();
    else if (heading) {
      flush();
      blocks.push({ kind: "heading", level: heading[1]!.length as 1 | 2 | 3, text: inline(heading[2]!) });
    } else if (item) {
      if (para.length) flush();
      (items ??= []).push(item[1]!);
    } else if (items && /^\s/.test(line)) items[items.length - 1] += " " + line.trim();
    else {
      if (items) flush();
      para.push(line.trim());
    }
  }
  flush();
  return blocks;
}

/** The spans of one line: `code`, **strong**, [a link](https://...) and text. */
export function inline(text: string): Inline[] {
  const out: Inline[] = [];
  const push = (span: Inline) => {
    const last = out.at(-1);
    if (span.kind === "text" && last?.kind === "text") last.text += span.text;
    else if (span.text !== "") out.push(span);
  };
  const span = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)\s]+)\)/g;
  let at = 0;
  for (let m = span.exec(text); m; m = span.exec(text)) {
    push({ kind: "text", text: text.slice(at, m.index) });
    if (m[1] !== undefined) push({ kind: "code", text: m[1] });
    else if (m[2] !== undefined) push({ kind: "strong", text: m[2] });
    else if (safeLink(m[4]!)) push({ kind: "link", text: m[3]!, href: m[4]! });
    else push({ kind: "text", text: m[3]! });
    at = m.index + m[0].length;
  }
  push({ kind: "text", text: text.slice(at) });
  return out;
}

/** Only an https address is followed: never javascript:, data: or a path on the host. */
const safeLink = (href: string) => {
  try {
    return new URL(href).protocol === "https:";
  } catch {
    return false;
  }
};
