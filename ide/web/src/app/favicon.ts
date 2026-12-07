// The tab's icon shows the state of every session the window knows: the mark
// with an amber slot when one waits for the user, a cyan slot while one works,
// and a hollow grey slot when nothing runs. The three files are the old app's
// (public/icon*.svg) and differ only in the slot.
import type { Session } from "../../../proto/ts/proto.ts";

export type Mark = "waiting" | "working" | "idle";

export function markFor(sessions: readonly Pick<Session, "state">[] | undefined): Mark {
  if (sessions?.some((s) => s.state === "waiting")) return "waiting";
  if (sessions?.some((s) => s.state === "working" || s.state === "starting")) return "working";
  return "idle";
}

export const markHref: Record<Mark, string> = { waiting: "/icon-waiting.svg", working: "/icon.svg", idle: "/icon-idle.svg" };

interface IconLink {
  getAttribute(name: string): string | null;
  setAttribute(name: string, value: string): void;
}

/** Keeps the icon link in step with the sessions; returns the unsubscribe. */
export function followFavicon(
  sessions: { get(): { sessions: readonly Pick<Session, "state">[] | undefined }; subscribe(l: () => void): () => void },
  link: IconLink | null | undefined = globalThis.document?.querySelector<HTMLLinkElement>('link[rel="icon"]'),
): () => void {
  if (!link) return () => {};
  const update = () => {
    const href = markHref[markFor(sessions.get().sessions)];
    if (link.getAttribute("href") !== href) link.setAttribute("href", href);
  };
  update();
  return sessions.subscribe(update);
}
