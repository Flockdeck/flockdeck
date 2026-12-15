// Whether Flockdeck was updated since this page loaded. The server keeps only
// the current release's files, so a page from before an update cannot load
// the views it has not opened yet: their files are gone, and only a reload
// gets the new ones.

/** The module a document starts: Vite's entry script, by the address in its src. */
export function entryOf(doc: { querySelector(selector: string): { getAttribute(name: string): string | null } | null }): string | undefined {
  return doc.querySelector('script[type="module"][src]')?.getAttribute("src") ?? undefined;
}

const entryIn = (html: string): string | undefined => /<script\b[^>]*\btype="module"[^>]*\bsrc="([^"]+)"/.exec(html)?.[1];

const servedPage = async (): Promise<string> => {
  const r = await fetch("/", { cache: "no-store" });
  return r.ok ? r.text() : "";
};

/**
 * Whether the page the server sends now starts other code than running, the
 * entry of this page. Anything not learned (no connection, no entry) is not
 * an update.
 */
export async function pageUpdated(page: () => Promise<string> = servedPage, running: string | undefined = entryOf(document)): Promise<boolean> {
  if (running === undefined) return false;
  try {
    const served = entryIn(await page());
    return served !== undefined && served !== running;
  } catch {
    return false;
  }
}

/**
 * A check, to run when the window is shown again, that offers a reload once a
 * new version is out: say shows the notice, whose button runs reload. It
 * never reloads by itself, as someone may be typing. It offers once a page.
 */
export function offerReload(
  say: (text: string, action: { label: string; run: () => void }) => void,
  reload: () => void = () => location.reload(),
  updated: () => Promise<boolean> = pageUpdated,
): () => Promise<void> {
  let offered = false;
  return async () => {
    if (offered) return;
    offered = true;
    if (await updated()) say("Flockdeck was updated since this page opened. Reload to use the new version.", { label: "Reload", run: reload });
    else offered = false;
  };
}
