// The status bar's word on the language servers: errors by language, and the
// servers that stopped. Apart from the results views, which load when shown.
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useSelect } from "../../app/store.ts";
import { plural } from "../../app/text.ts";
import { errorCounts, languageName } from "./model.ts";

// The status bar is always on screen and diagnostics come with each edit, so
// it is drawn again only when what it says changes.
const sameJSON = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

export function LanguageStatus() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  const { counts, broken } = useSelect(
    app.desk.lsp.store,
    ({ problems, servers }) => ({
      counts: errorCounts(problems, projectId, checkout),
      broken: Object.values(servers).filter((s) => s.projectId === projectId && (s.checkout ?? "") === checkout && s.state === "failed"),
    }),
    sameJSON,
  );
  return (
    <>
      {broken.map((s) => (
        <button key={`${s.server}:${s.projectId}`} type="button" class="status-item is-bad" title={s.message} onClick={() => void app.attempt(() => app.desk.lsp.restart(s))}>
          {s.server} stopped. Restart
        </button>
      ))}
      {counts.map((c) => (
        <button key={c.language} type="button" class="status-item" onClick={() => app.showDock("problems")}>
          {languageName(c.language)}: {plural(c.errors, "error")}
        </button>
      ))}
    </>
  );
}
