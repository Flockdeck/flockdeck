// What a commit box says of the sessions in the same checkout: one working
// there can be part way through a file, and one that wrote a checked file a
// few minutes ago may not have finished with it (Session.writes, minor 10).
import type { Session } from "../../../proto/ts/proto.ts";
import { useAppPick } from "../app/ctx.ts";
import { useNow } from "../app/now.ts";
import { plural } from "../app/text.ts";
import { folderKey } from "../repos/repos.ts";

/** How long after a write a session that wrote a checked file is named. */
export const recentWrite = 5 * 60_000;

const ago = (ms: number) => (ms < 60_000 ? `${Math.max(1, Math.round(ms / 1000))} s ago` : `${Math.round(ms / 60_000)} min ago`);

/** The checkout's folder as a session names it: "" is the project's own. */
const folderOf = (checkout: string, root: string) => folderKey(checkout || root);

/**
 * What to say of the sessions of the checkout whose folder is folder ("" for
 * the project's own), given the checked files, relative to it, at now.
 */
export function writersText(sessions: readonly Session[], at: { projectId: string | undefined; folder: string; root: string; checked: readonly string[] }, now: number): string | undefined {
  const folder = folderOf(at.folder, at.root);
  const lines: string[] = [];
  let working = 0;
  for (const s of sessions) {
    if (s.projectId !== at.projectId) continue;
    const own = folderOf(s.checkout, at.root);
    // A repository inside the session's folder, as in a project folder that holds several.
    const prefix = own === folder ? "" : folder.startsWith(own + "/") ? folder.slice(own.length + 1) + "/" : undefined;
    if (prefix === undefined) continue;
    const wrote = (s.writes ?? []).filter((w) => w.path.toLowerCase().startsWith(prefix) && at.checked.includes(w.path.slice(prefix.length)) && now - Date.parse(w.at) < recentWrite);
    const what = wrote.length === 0 ? "" : `${wrote[0]!.path.slice(prefix.length)}${wrote.length > 1 ? ` and ${plural(wrote.length - 1, "other checked file")}` : ""} ${ago(now - Date.parse(wrote[0]!.at))}`;
    if (s.state === "working" || s.state === "starting") {
      working++;
      lines.push(`${s.name} is working in this checkout${what ? `, and wrote ${what}` : ""}.`);
    } else if (what) lines.push(`${s.name} wrote ${what}.`);
  }
  if (lines.length === 0) return undefined;
  const advice = working === 0 ? "Check the diff to see that it is finished." : `A file being written now would be committed half done: check the diff, or commit once ${working === 1 && lines.length === 1 ? "it stops" : "they stop"}.`;
  // Several sessions are counted, as before, when none wrote a checked file.
  if (lines.length > 1 && lines.every((l) => l.endsWith(" is working in this checkout."))) return `${lines.length} sessions are working in this checkout. ${advice}`;
  return `${lines.join(" ")} ${advice}`;
}

/** The line under a commit box, said as it appears and as it goes. checked is relative to folder, the checkout's folder or "" for the project's own. */
export function Writers(p: { folder: string; checked: readonly string[] }) {
  const { sessions = [], projectId, projects } = useAppPick("sessions", "projectId", "projects");
  const root = projects?.find((x) => x.id === projectId)?.root ?? "";
  const writing = sessions.some((s) => s.writes?.length);
  const now = useNow(writing, 10_000);
  const text = writersText(sessions, { projectId, folder: p.folder, root, checked: p.checked }, writing ? now : Date.now());
  return (
    <span class={text ? "is-waiting" : "sr"} aria-live="polite">
      {text}
    </span>
  );
}
