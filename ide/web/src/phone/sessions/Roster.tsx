import { useContext, useEffect, useState } from "preact/hooks";
import { Loading } from "../../app/loading.tsx";
import { StateDot } from "../../app/statedot.tsx";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Button } from "../../controls/Button.tsx";
import { Input } from "../../controls/Field.tsx";
import { Announce } from "../../controls/Announce.tsx";
import { ago, dot, filterFrom, sessionMatches, shownText, waitedEvery } from "../../sessions/row.ts";
import { useNow } from "../../app/now.ts";
import { raiseText } from "../../devices/trouble.ts";
import { cardLine, roster, usageLine } from "./groups.ts";
import { useCurrent, useStore } from "../../app/store.ts";
import { memo } from "../../app/memo.ts";
import type { Session, StatusResult } from "../../../../proto/ts/proto.ts";
import { operationText, underWay } from "../../gitlog/ops.ts";
import { plural, visible } from "../../app/text.ts";
import { clashText, sessionClashes } from "../../trees/clashes.ts";
import { useTeam } from "../../team/state.ts";
import { teamText } from "../team/model.ts";
import { useMoved } from "../app/hold.ts";
import { RemoteContext } from "../../devices/Remote.tsx";
import { offerPutOff } from "./offer.ts";
import { ProviderBadge } from "../../providers/ProviderBadge.tsx";
import { MoveBackNotice } from "../../limits/MoveBackNotice.tsx";

/**
 * The merge, rebase or other operation stopped in the folder shown, said
 * above the sessions with where it is resolved; undefined when none is.
 */
export function underWayText(s: StatusResult | undefined, watchOnly: boolean): { title: string; line: string } | undefined {
  const op = s && underWay(s);
  if (!s || !op || op === "bisect") return undefined;
  const title = `${operationText(op, "").title} on ${visible(s.checkout.branch) || "a detached HEAD"}`;
  const left = s.changes.filter((c) => c.conflict).length;
  if (watchOnly) return { title, line: `${left ? `${plural(left, "file")} in conflict. ` : ""}An Owner device can resolve it, or you can at the machine.` };
  return { title, line: left ? `${plural(left, "file")} in conflict: resolve or abort in Review.` : "No conflicts are left: finish it in Review." };
}

interface RowHandlers {
  open(e: MouseEvent, id: string): void;
  branch(e: MouseEvent, id: string): void;
}

/** A session's row, drawn again only when its session or what it says changes, not for another session's event. */
const RosterRow = memo(function RosterRow(p: { s: Session; line: string; clash?: string; on: { current: RowHandlers } }) {
  const { s } = p;
  return (
    <div class="phone-row-pair">
      <button type="button" class="phone-row" data-focus-key={s.id} onClick={(e) => p.on.current.open(e, s.id)}>
        <StateDot state={dot(s)} />
        <span class="phone-row-text">
          <b>
            {s.name}
            <ProviderBadge id={s.provider} />
            {s.pinned && <span class="muted"> (pinned)</span>}
          </b>
          <span class="muted">{p.line}</span>
          {p.clash && <span class="muted">{p.clash}</span>}
        </span>
        <span aria-hidden="true">›</span>
      </button>
      <button type="button" class="phone-row-side" data-focus-key={`${s.id} branch`} aria-label={`Branch: what ${s.name} did`} onClick={(e) => p.on.current.branch(e, s.id)}>
        Branch
      </button>
    </div>
  );
});

type Offer = typeof import("./PushOffer.tsx").PushOffer;

/** The offer to notify this phone, whose code loads only when it is to show. */
function useOffer(load: boolean): Offer | undefined {
  const [offer, setOffer] = useState<Offer>();
  useEffect(() => {
    if (load) void import("./PushOffer.tsx").then((m) => setOffer(() => m.PushOffer), () => {});
  }, [load]);
  return offer;
}

export function Roster(p: { onOpen: (sessionId: string) => void; onBranch: (sessionId: string, worktrees?: string[]) => void; onStart: () => void; onTeam: () => void; onReview?: () => void }) {
  const app = useApp();
  const { sessions, projects = [], usage, requests, status } = useAppPick("sessions", "projects", "usage", "requests", "conn", "status");
  const stopped = underWayText(typeof status === "object" ? status : undefined, app.watchOnly);
  const [only, setOnly] = useState<string>();
  const [query, setQuery] = useState("");
  const forecast = useStore(app.forecast.store);
  const helpers = useTeam()?.helpers ?? [];
  const filter = projects.some((x) => x.id === only) ? only : undefined;
  const projectName = (id: string) => projects.find((x) => x.id === id)?.name ?? "";
  // With many sessions, one is found by its name, folder, state or project.
  const finding = query.trim() !== "";
  const inView = roster(sessions ?? [], filter);
  const groups = finding ? roster((sessions ?? []).filter((s) => sessionMatches(s, query, projectName(s.projectId))), filter) : inView;
  const many = inView.reduce((n, g) => n + g.sessions.length, 0) >= filterFrom;
  // How long each in Needs you has waited, kept current while one does.
  const now = useNow(groups[0]?.title === "Needs you", waitedEvery);
  // With every project's sessions listed, each row names its project.
  const several = projects.length > 1 && !filter;
  // A session that changes state moves to another group. A tap that lands
  // just after is held: it was meant for the row that was there. A key
  // press is not, as it acts on the row that has the focus.
  const moved = useMoved(groups.map((g) => `${g.title}:${g.sessions.map((s) => s.id).join(",")}`).join("\n"));
  const tap = (e: MouseEvent, go: () => void) => (moved && e.detail > 0 ? undefined : go());
  const on = useCurrent<RowHandlers>({
    open: (e, id) => tap(e, () => p.onOpen(id)),
    branch: (e, id) => tap(e, () => p.onBranch(id, helpers.find((h) => h.sessionId === id)?.worktrees)),
  });
  // Only a remote window is a device of the machine's, which push reaches.
  const machine = useContext(RemoteContext)?.machineId;
  const PushOffer = useOffer(!!machine && !offerPutOff(app.storage, machine));
  if (!sessions) return <Loading text="Connecting..." />;
  // Team: above the sessions once there are helpers; before, below them as the way to start one.
  const teamRow = (
    <button type="button" class="phone-row" onClick={p.onTeam}>
      <span class="phone-row-text">
        <b>{helpers.length ? teamText(helpers) : "Team"}</b>
        <span class="muted">{helpers.length ? "Who started whom, what each is doing, and their branches" : "Start a team: a manager session splits the work among helpers"}</span>
      </span>
      <span aria-hidden="true">›</span>
    </button>
  );
  return (
    <>
      {PushOffer && machine && <PushOffer machine={machine} />}
      <MoveBackNotice sessions={sessions} />
      {stopped && (
        <button type="button" class="phone-row" onClick={p.onReview}>
          <span class="phone-row-text">
            <b>{stopped.title}</b>
            <span class="muted">{stopped.line}</span>
          </span>
          <span aria-hidden="true">›</span>
        </button>
      )}
      {projects.length > 1 && (
        <div class="phone-filter" role="group" aria-label="Project">
          {[{ id: undefined, name: "All" }, ...projects].map((x) => (
            <button key={x.id ?? ""} type="button" aria-pressed={x.id === filter} onClick={() => setOnly(x.id)}>
              {x.name}
            </button>
          ))}
        </div>
      )}
      {helpers.length > 0 && teamRow}
      {(many || finding) && (
        <div class="phone-find">
          <Input label="Find a session" query value={query} onInput={setQuery} />
          <Announce text={finding ? shownText(groups.reduce((n, g) => n + g.sessions.length, 0)) : ""} />
        </div>
      )}
      {finding && groups.length === 0 && <p class="phone-page muted">No sessions match.</p>}
      {groups.length === 0 && !finding && (
        <div class="phone-page">
          {projects.length === 0 ? (
            <>
              <b>No project is open on {app.machine}</b>
              <p class="muted">{app.watchOnly ? raiseText(app.machine) : "Open a project in Start, and its sessions are listed here."}</p>
            </>
          ) : (
            <>
              <b>{filter ? `No sessions in ${projects.find((x) => x.id === filter)!.name}` : "No sessions"}</b>
              <p class="muted">A session is Claude Code working in a project. Start one, and it is listed here with its state.</p>
            </>
          )}
          {!app.watchOnly && (
            // Start opens on the project shown here.
            <Button variant="primary" onClick={() => (filter ? app.switchProject(filter, p.onStart) : p.onStart())}>
              {projects.length === 0 ? "Open a project" : "New session"}
            </Button>
          )}
        </div>
      )}
      {groups.map((g) => (
        <section key={g.title} aria-label={g.title}>
          <h2 class="phone-heading">{g.title}</h2>
          {g.sessions.map((s) => {
            const clashes = sessionClashes(forecast, s);
            const line = cardLine(s, projects.find((x) => x.id === s.projectId)?.name ?? "closed project", requests, several) + (g.title === "Needs you" ? `, ${ago(s.stateSince, now)} ago` : "");
            return <RosterRow key={s.id} s={s} line={line} clash={clashes.length > 0 ? clashText(clashes) : undefined} on={on} />;
          })}
        </section>
      ))}
      {helpers.length === 0 && !app.watchOnly && !finding && teamRow}
      {usageLine(usage) && <p class="muted phone-usage">{usageLine(usage)}</p>}
    </>
  );
}
