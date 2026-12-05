import { useState } from "preact/hooks";
import { Loading, StateDot } from "../../app/bits.tsx";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { dot } from "../../sessions/model.ts";
import { chipText } from "../../usage/model.ts";
import { reason, roster } from "./groups.ts";

export function Roster(p: { onOpen: (sessionId: string) => void; onStart: () => void }) {
  const app = useApp();
  const { sessions, projects = [], usage } = useAppState();
  const [only, setOnly] = useState<string>();
  if (!sessions) return <Loading text="Connecting..." />;
  const filter = projects.some((x) => x.id === only) ? only : undefined;
  const groups = roster(sessions, filter);
  return (
    <>
      {projects.length > 1 && (
        <div class="phone-filter" role="group" aria-label="Project">
          {[{ id: undefined, name: "All" }, ...projects].map((x) => (
            <button key={x.id ?? ""} type="button" aria-pressed={x.id === filter} onClick={() => setOnly(x.id)}>
              {x.name}
            </button>
          ))}
        </div>
      )}
      {usage && usage.windows.length > 0 && <p class="muted phone-usage">{chipText(usage, false)}</p>}
      {groups.length === 0 && (
        <div class="phone-page">
          <b>No sessions</b>
          {!app.watchOnly && (
            <Button variant="primary" onClick={p.onStart}>
              Start
            </Button>
          )}
        </div>
      )}
      {groups.map((g) => (
        <section key={g.title} aria-label={g.title}>
          <h2 class="phone-heading">{g.title}</h2>
          {g.sessions.map((s) => (
            <button key={s.id} type="button" class="phone-row" onClick={() => p.onOpen(s.id)}>
              <StateDot state={dot(s)} />
              <span class="phone-row-text">
                <b>{s.name}</b>
                <span class="muted">
                  {reason(s)}
                  {!filter && projects.length > 1 && `, ${projects.find((x) => x.id === s.projectId)?.name ?? "closed project"}`}
                </span>
              </span>
              <span aria-hidden="true">›</span>
            </button>
          ))}
        </section>
      ))}
    </>
  );
}
