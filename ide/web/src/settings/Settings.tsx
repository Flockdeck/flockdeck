// Settings: a list of sections and the one chosen, which a search narrows.
import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { pages } from "./pages.tsx";
import "./settings.css";

/** The pages that have what query names, in their name or a setting's, with the settings it names. */
export function findSettings(query: string): { id: string; matched: string[] }[] {
  const q = query.trim().toLowerCase();
  if (!q) return pages.map((p) => ({ id: p.id, matched: [] }));
  return pages.flatMap((p) => {
    const matched = p.settings.filter((s) => s.toLowerCase().includes(q));
    return matched.length || p.label.toLowerCase().includes(q) ? [{ id: p.id, matched }] : [];
  });
}

export function SettingsTab() {
  const app = useApp();
  const { settingsPage } = useAppPick("settingsPage");
  const [query, setQuery] = useState("");
  const current = pages.find((p) => p.id === settingsPage) ?? pages[0]!;
  const Page = current.page;
  const found = findSettings(query);
  const go = (id: string) => app.store.set({ settingsPage: id });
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
              if (e.key === "Enter" && found[0]) go(found[0].id);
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
              return (
                <button key={id} type="button" aria-current={id === current.id ? "page" : undefined} onClick={() => go(id)}>
                  {p.label}
                  {matched.length > 0 && <span class="settings-matched">{matched.join(", ")}</span>}
                </button>
              );
            })}
            {found.length === 0 && <p class="muted settings-none">No settings match "{query.trim()}".</p>}
          </nav>
        </div>
        <div class="settings-body">
          <h2 class="sr">{current.label}</h2>
          <Page key={current.id} />
        </div>
      </div>
    </div>
  );
}
