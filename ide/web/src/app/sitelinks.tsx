// The sites the host names in what it says, such as where to get Ollama,
// as links. A link to another site opens in the browser; in the desktop
// window that is the system browser (desktopBridge.ts).
import type { ComponentChildren } from "preact";

/** The sites the host names, by the words it names them with. */
const sites: Record<string, string> = { "ollama.com": "https://ollama.com" };
const named = new RegExp(`\\b(${Object.keys(sites).map((s) => s.replace(/\./g, "\\.")).join("|")})\\b`);

/** text, with each site the host names in it as a link to that site. */
export function SiteLinks({ text }: { text: string }): ComponentChildren {
  return text.split(named).map((part, i) =>
    i % 2 === 1 ? (
      <a key={i} href={sites[part]} target="_blank" rel="noreferrer">
        {part}
      </a>
    ) : (
      part
    ),
  );
}
