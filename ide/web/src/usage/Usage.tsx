// The usage chip and its popover.
import { useEffect, useRef, useState } from "preact/hooks";
import { Chip, Placeholder, Switch } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { useStats } from "../sessions/stats.ts";
import { chipText, context, cost, resets, spent, windowName } from "./model.ts";
import "./usage.css";

/** back gives the focus to the chip that opened it. */
function Popover({ close, back }: { close: () => void; back: () => void }) {
  const app = useApp();
  const { usage } = useAppPick("usage", "conn");
  const running = useSelect(app.store, (st) => (st.sessions ?? []).filter((s) => s.state !== "exited"));
  const stats = useStats();
  const saving = useAction();
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // Kept here: the ref is cleared before the cleanup runs.
    const el = box.current;
    el?.focus();
    const outside = (e: Event) => !(e.target as Element).closest(".usage") && close();
    document.addEventListener("pointerdown", outside, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      // Back to the chip only from the popover: a click or Tab elsewhere keeps
      // its focus. The chip, not what had the focus: Safari does not focus a
      // button that is clicked.
      const at = document.activeElement;
      if (!at || at === document.body || el?.contains(at)) back();
    };
  }, []);
  // The switch is disabled while it saves, which drops its focus to the page,
  // where Esc no longer reaches the popover.
  useEffect(() => {
    if (document.activeElement === document.body) box.current?.focus();
  });
  return (
    <div
      class="usage-pop"
      role="dialog"
      aria-label="Usage"
      tabIndex={-1}
      ref={box}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        e.stopPropagation();
        close();
      }}
      // Tab out of it closes it, as a click outside does.
      onFocusOut={(e) => {
        const to = e.relatedTarget as Element | null;
        if (to && !to.closest(".usage")) close();
      }}
    >
      <b>Usage</b>
      {usage?.windows.map((w) => (
        <div class="usage-limit" key={w.name}>
          <span>{windowName(w)}</span>
          <meter min={0} max={100} high={80} value={w.percent} aria-label={windowName(w)} />
          <span class="muted">{[`${w.percent}%`, resets(w.resetsAt)].filter(Boolean).join(", ")}</span>
        </div>
      ))}
      {usage?.statusLine && usage.windows.length === 0 && usage.sessions.length === 0 && <Placeholder>No usage reported yet</Placeholder>}
      {running.length > 0 && (
        <table class="table">
          <thead>
            <tr>
              <th>Session</th>
              <th>Context</th>
              <th>Cost</th>
              <th>CPU</th>
              <th>Memory</th>
            </tr>
          </thead>
          <tbody>
            {running.map((s) => {
              const u = usage?.sessions.find((x) => x.id === s.id);
              const p = stats?.find((x) => x.id === s.id);
              return (
                <tr key={s.id}>
                  <td class="ellipsis">{s.name}</td>
                  <td>{context(u) || "-"}</td>
                  <td>{cost(u) || "-"}</td>
                  <td>{p?.cpuPercent === undefined ? "-" : `${Math.round(p.cpuPercent)}%`}</td>
                  <td>{p ? `${Math.round(p.memory / (1 << 20))} MB` : "-"}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <Switch
        label="Read limits from the status line"
        checked={usage?.statusLine ?? false}
        saving={!!saving.busy}
        disabled={!usage || app.readOnly}
        onChange={(on) => void saving.attempt(() => app.setStatusLine(on))}
      />
      <span class="muted">
        Limits show for Pro and Max sign-ins. With an API key only cost shows. Applies to sessions started or restarted from now on. Your own
        status line still shows.
      </span>
    </div>
  );
}

export function UsageButton() {
  const { usage, width } = useAppPick("usage", "width");
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLSpanElement>(null);
  return (
    <span class="usage" ref={wrap}>
      <Chip expanded={open} onClick={() => setOpen(!open)}>
        {width === "wide" || width === "full" ? [chipText(usage, false), spent(usage)].filter(Boolean).join(" · ") : chipText(usage, true)}
      </Chip>
      {open && <Popover close={() => setOpen(false)} back={() => wrap.current?.querySelector<HTMLElement>(".chip")?.focus()} />}
    </span>
  );
}
