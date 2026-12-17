// Settings: a list of sections and the one chosen, which a search narrows.
import { useEffect, useRef, useState } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { pages } from "./pages.tsx";
import { Announce, Banner } from "../controls/index.ts";
import { plural } from "../app/text.ts";
import { raiseText } from "../devices/trouble.ts";
import "./settings.css";

/** The pages that have what query names, in their name or a setting's or its aliases, with the settings it names. */
export function findSettings(query: string): { id: string; matched: string[] }[] {
  const q = query.trim().toLowerCase();
  if (!q) return pages.map((p) => ({ id: p.id, matched: [] }));
  return pages.flatMap((p) => {
    const matched = p.settings.filter((s) => [s, ...(p.aliases?.[s] ?? [])].some((w) => w.toLowerCase().includes(q)));
    return matched.length || p.label.toLowerCase().includes(q) ? [{ id: p.id, matched }] : [];
  });
}

/** Above a page: whose settings these are, and, on a device that cannot change them, why. */
export function KeptBy({ keptBy, allProjects, someOnDevice }: { keptBy: "host" | "project" | "device"; allProjects?: boolean | undefined; someOnDevice?: boolean | undefined }) {
  const app = useApp();
  useAppPick("conn", "projects", "projectId");
  if (keptBy === "device") return <p class="muted settings-kept">Kept on this device. Each device has its own.</p>;
  const project = app.project;
  const line =
    keptBy === "project" && project
      ? `Kept for ${project.name} on ${app.machine}, for every device. Other projects have their own.`
      : allProjects
        ? someOnDevice
          ? `Kept on ${app.machine} for every project, and the same on every device, apart from those that say they are kept on this device.`
          : `Kept on ${app.machine} for every project, and the same on every device.`
        : undefined;
  return (
    <>
      {line && <p class="muted settings-kept">{line}</p>}
      {app.watchOnly && (
        <Banner tone="info" title={readOnlyText(app.machine, someOnDevice)}>
          <span>{raiseText(app.machine)}</span>
        </Banner>
      )}
    </>
  );
}

/**
 * The element on a page that shows the setting named name: the one whose own
 * text is the name, in any letter case, or else the first that starts with it
 * as whole words, as "Invite (optional)", "Add provider..." and "Claude Code
 * on build-01" do; then its field or row.
 */
export function settingElement(root: HTMLElement, name: string): HTMLElement | undefined {
  const want = name.trim().toLowerCase();
  // Its own text, not its children's: a field's label, not the field.
  const own = (el: Element) => [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join("").trim().toLowerCase();
  const all = [...root.querySelectorAll<HTMLElement>("*")];
  const starts = (text: string) => text.startsWith(want) && /^\W/.test(text.slice(want.length));
  const el = all.find((x) => own(x) === want) ?? all.find((x) => starts(own(x)));
  // A field's label is inside the field, which holds its control too.
  // A shortcut's name is a term of a row that holds its keys and Change.
  return el && (el.closest<HTMLElement>(".field") ?? el.closest<HTMLElement>("dt")?.parentElement ?? el.closest<HTMLElement>("label, h3") ?? el);
}

// How long a setting found by Search is marked, in milliseconds.
const foundMs = 2000;

/**
 * Once the page holding it has drawn, scrolls to the setting Search found,
 * marks it a moment, and gives its control the focus. Pages load when first
 * opened, so it looks again until the setting appears, for up to 5 seconds.
 */
function useSeek(body: { current: HTMLElement | null }, seek: { name: string; n: number } | undefined) {
  useEffect(() => {
    const root = body.current;
    if (!seek || !root) return;
    let marked: HTMLElement | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tryFind = () => {
      const el = settingElement(root, seek.name);
      if (!el) return false;
      el.classList.add("is-found");
      el.scrollIntoView?.({ block: "center" });
      el.querySelector<HTMLElement>("input, select, textarea, button")?.focus({ preventScroll: true });
      marked = el;
      timer = setTimeout(() => el.classList.remove("is-found"), foundMs);
      return true;
    };
    // Looked for again a few times a second until it shows, for a while.
    let tries = 0;
    const poll = setInterval(() => (tryFind() || ++tries > 50) && clearInterval(poll), 100);
    if (tryFind()) clearInterval(poll);
    return () => {
      clearInterval(poll);
      clearTimeout(timer);
      marked?.classList.remove("is-found");
    };
  }, [seek?.n]);
}

/** What a settings search found, as read out. */
export function searchText(query: string, found: readonly { matched: readonly string[] }[]): string {
  if (found.length === 0) return `No settings match "${query.trim()}".`;
  const settings = found.reduce((n, f) => n + f.matched.length, 0);
  return `${plural(found.length, "page")}${settings ? `, ${plural(settings, "setting")}` : ""}. Enter opens the first.`;
}

/** The most settings a page lists under it as found; the rest are counted. */
export const shownMatches = 4;

/** What a Watch device is told above the settings it can only read. */
export const readOnlyText = (machine: string, someOnDevice = false) =>
  `You can see these settings for ${machine}. Only an Owner device can change them${someOnDevice ? ", apart from those kept on this device" : ""}.`;

export function SettingsTab() {
  const app = useApp();
  const { settingsPage, settingsSeek } = useAppPick("settingsPage", "settingsSeek");
  const [query, setQuery] = useState("");
  const current = pages.find((p) => p.id === settingsPage) ?? pages[0]!;
  const Page = current.page;
  const found = findSettings(query);
  // The setting Search went to, shown once its page has drawn.
  const [seek, setSeek] = useState<{ name: string; n: number }>();
  const body = useRef<HTMLDivElement>(null);
  useSeek(body, seek);
  // A setting another view sent Settings to, as a limit notice sends Add a provider.
  useEffect(() => {
    if (!settingsSeek) return;
    app.store.set({ settingsSeek: undefined });
    setSeek((s) => ({ name: settingsSeek.name, n: (s?.n ?? 0) + 1 }));
  }, [settingsSeek?.n]);
  const go = (id: string, setting?: string) => {
    app.store.set({ settingsPage: id });
    if (setting) setSeek((s) => ({ name: setting, n: (s?.n ?? 0) + 1 }));
  };
  // The page open stays in the narrow window's list, which shows the page chosen.
  const listed = pages.filter((p) => p.id === current.id || found.some((f) => f.id === p.id));
  return (
    <div class="settings-wrap">
      <div class="settings">
        <div class="settings-side">
          <input
            type="search"
            class="input settings-find"
            aria-label="Search settings"
            placeholder="Search settings"
            value={query}
            onInput={(e) => setQuery(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && found[0]) go(found[0].id, found[0].matched[0]);
            }}
          />
          <select class="input settings-pick" aria-label="Settings page" value={current.id} onInput={(e) => go(e.currentTarget.value)}>
            {listed.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label}
              </option>
            ))}
          </select>
          <nav class="settings-nav" aria-label="Settings">
            {found.map(({ id, matched }) => {
              const p = pages.find((x) => x.id === id)!;
              const more = matched.length - shownMatches;
              return (
                <div key={id} class="settings-hit">
                  <button type="button" aria-current={id === current.id ? "page" : undefined} onClick={() => go(id, matched[0])}>
                    {p.label}
                  </button>
                  {/* Each setting found goes to its own row. */}
                  {matched.slice(0, shownMatches).map((m) => (
                    <button key={m} type="button" class="settings-matched" aria-label={`${m}, in ${p.label}`} onClick={() => go(id, m)}>
                      {m}
                    </button>
                  ))}
                  {more > 0 && <span class="settings-more muted">and {more} more</span>}
                </div>
              );
            })}
            {found.length === 0 && <p class="muted settings-none">No settings match "{query.trim()}".</p>}
          </nav>
          <Announce text={query.trim() ? searchText(query, found) : ""} />
        </div>
        <div class="settings-body" ref={body}>
          <h2 class="sr">{current.label}</h2>
          <KeptBy keptBy={current.keptBy} allProjects={current.allProjects} someOnDevice={current.someOnDevice} />
          <Page key={current.id} />
        </div>
      </div>
    </div>
  );
}
