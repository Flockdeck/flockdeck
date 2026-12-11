// Settings: a list of sections and the one chosen.
import { useApp, useAppPick } from "../app/ctx.ts";
import { pages } from "./pages.tsx";
import "./settings.css";

export function SettingsTab() {
  const app = useApp();
  const { settingsPage } = useAppPick("settingsPage");
  const current = pages.find((p) => p.id === settingsPage) ?? pages[0]!;
  const Page = current.page;
  return (
    <div class="settings-wrap">
      <div class="settings">
        <select
          class="input settings-pick"
          aria-label="Settings page"
          value={current.id}
          onInput={(e) => app.store.set({ settingsPage: e.currentTarget.value })}
        >
          {pages.map((p) => (
            <option key={p.id} value={p.id}>
              {p.label}
            </option>
          ))}
        </select>
        <nav class="settings-nav" aria-label="Settings">
          {pages.map((p) => (
            <button
              key={p.id}
              type="button"
              aria-current={p.id === current.id ? "page" : undefined}
              onClick={() => app.store.set({ settingsPage: p.id })}
            >
              {p.label}
            </button>
          ))}
        </nav>
        <div class="settings-body">
          <h2 class="sr">{current.label}</h2>
          <Page key={current.id} />
        </div>
      </div>
    </div>
  );
}
