// set-general and its neighbours: a list of sections and the one chosen.
import { useApp, useAppState } from "../app/ctx.ts";
import { pages } from "./pages.tsx";
import "./settings.css";

export function SettingsTab() {
  const app = useApp();
  const { settingsPage } = useAppState();
  const current = pages.find((p) => p.id === settingsPage) ?? pages[0]!;
  const Page = current.page;
  return (
    <div class="settings">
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
  );
}
