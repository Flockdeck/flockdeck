// The dock's Problems view: every problem the language servers have reported
// for the checkout, by file, with the severities shown picked. A click goes
// to the problem's line. Messages come from the servers, so control and
// bidirectional characters in them are shown, not obeyed.
import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useStore } from "../../app/store.ts";
import { plural, visible } from "../../app/text.ts";
import { Placeholder } from "../../controls/index.ts";
import { fileKey } from "../../files/buffers.ts";
import { maxProblemsShown, problemGroups, severityOf, type Severity } from "./model.ts";

const names: Record<Severity, [string, string]> = { errors: ["error", "Errors"], warnings: ["warning", "Warnings"], info: ["note", "Information"] };
const marks: Record<Severity, string> = { errors: "●", warnings: "▲", info: "i" };

export function ProblemsView() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  const { problems, problemsShown } = useStore(app.lsp.store);
  const shown = new Set(problemsShown);
  const { groups, counts, cut } = problemGroups(problems, projectId, checkout, shown);
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const flip = (s: Severity) => app.lsp.store.set({ problemsShown: shown.has(s) ? problemsShown.filter((x) => x !== s) : [...problemsShown, s] });
  return (
    <>
      <div class="problems-filters" role="group" aria-label="Show">
        {(Object.keys(names) as Severity[]).map((s) => (
          <label key={s}>
            <input type="checkbox" checked={shown.has(s)} onChange={() => flip(s)} /> {names[s][1]} {counts[s]}
          </label>
        ))}
      </div>
      {!groups.length && <Placeholder>{counts.errors + counts.warnings + counts.info ? "No problems of the kinds shown" : "No problems"}</Placeholder>}
      <ul class="problems" aria-label="Problems">
        {groups.map((g) => {
          const key = fileKey(g.ref);
          const open = !closed.has(key);
          return (
            <li key={key}>
              <button
                type="button"
                class="problems-file"
                aria-expanded={open}
                onClick={() => setClosed((c) => (open ? new Set([...c, key]) : new Set([...c].filter((k) => k !== key))))}
              >
                <span class="muted">{open ? "▾" : "▸"}</span> {visible(g.ref.path)} <span class="muted">{plural(g.list.length, "problem")}</span>
              </button>
              {open && (
                <ul>
                  {g.list.map((d, i) => (
                    <li key={i}>
                      <button
                        type="button"
                        class="lsp-row"
                        onClick={() => app.open({ kind: "file", path: g.ref.path, checkout: g.ref.checkout, line: d.range.start.line + 1, col: d.range.start.character + 1 })}
                      >
                        <span class={`problems-mark problems-${severityOf(d)}`} aria-label={names[severityOf(d)][0]}>
                          {marks[severityOf(d)]}
                        </span>
                        <span>{visible(d.message.split("\n")[0]!)}</span>
                        <span class="muted">
                          {d.source ? `${visible(d.source)} · ` : ""}
                          {d.range.start.line + 1}:{d.range.start.character + 1}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          );
        })}
      </ul>
      {cut && <p class="muted">Only the first {maxProblemsShown} problems are listed.</p>}
    </>
  );
}
