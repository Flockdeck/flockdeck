// The run configurations of a project: each runs its command in a shell of the dock.
import { useState } from "preact/hooks";
import { whyNoDebug } from "../debug/debug.ts";
import { whyNoCoverage, whyNoTests } from "../testing/tests.ts";
import type { DebugAdapters, RunConfig } from "../../../proto/ts/proto.ts";
import { Announce, Banner, Button, Dialog, Input, Placeholder, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useKeys } from "../app/keyLabels.ts";
import { useLoad } from "../app/load.ts";
import { useStore } from "../app/store.ts";
import { visible } from "../app/text.ts";
import { loadScriptOffers, type OfferSource, type ScriptOffer } from "./scripts.ts";
import { envSummary, envText, parseEnv } from "./runs.ts";
import { OwnerButton } from "../app/owner.tsx";
import { severalRepos } from "../repos/repos.ts";

const blank: RunConfig = { id: "", name: "", command: "" };

/** The name of a configuration saved as new without being renamed. */
export const copyName = (name: string): string => `${name.trim()} copy`;

/** What a command can do besides run, said in the dialog as it is typed: run as tests, and be debugged. */
export function abilities(run: Pick<RunConfig, "command">, adapters?: DebugAdapters): string {
  const tests = whyNoTests(run);
  const debug = whyNoDebug({ id: "", name: "", command: run.command }, adapters);
  if (!tests && !debug) return "It can also run in the test runner, and be debugged.";
  if (!debug) return `It can be debugged. ${tests}`;
  if (!tests) return `It can also run in the test runner. ${debug}`;
  return `It runs in a terminal. ${tests} ${debug}`;
}

function RunDialog(p: { run: RunConfig; done: () => void }) {
  const app = useApp();
  const { adapters } = useStore(app.desk.debug.store);
  const [run, setRun] = useState(p.run);
  const [envLines, setEnvLines] = useState(envText(p.run.env));
  const saving = useAction();
  const set = (patch: Partial<RunConfig>) => setRun((r) => ({ ...r, ...patch }));
  const env = parseEnv(envLines);
  // asNew: saved as a configuration of its own, the one edited left as it was.
  const save = (asNew = false) =>
    saving.run(async () => {
      if ("error" in env) return;
      const { env: _, ...rest } = run;
      const name = asNew && run.name.trim() === p.run.name.trim() ? copyName(run.name) : run.name;
      await app.desk.runs.save({ ...rest, ...(asNew && { id: "", name }), ...(env.env.length > 0 && { env: env.env }) });
      p.done();
    });
  const remove = () => {
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${p.run.name}?`,
        text: "Its shell stays open if it is running.",
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: () => app.desk.runs.remove(p.run.id),
      },
    });
    p.done();
  };
  const missing = !run.name.trim() ? "Name the configuration" : !run.command.trim() ? "Write the command" : "error" in env ? env.error : undefined;
  return (
    <Dialog
      title={p.run.id ? "Edit run configuration" : "New run configuration"}
      onCancel={p.done}
      actions={
        <>
          <Button variant="primary" disabledReason={saving.busy ? "Saving..." : missing} onClick={() => void save()}>
            Save
          </Button>
          {/* The same command with other arguments or variables, as a configuration of its own. */}
          {p.run.id && (
            <Button disabledReason={saving.busy ? "Saving..." : missing} onClick={() => void save(true)}>
              Save as new
            </Button>
          )}
          {p.run.id && (
            <Button variant="danger" onClick={remove}>
              Delete...
            </Button>
          )}
          <Button onClick={p.done}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={run.name} onInput={(name) => set({ name })} error={saving.error} />
      <Input label="Command" value={run.command} onInput={(command) => set({ command })} />
      {run.command.trim() && (
        <p class="muted" aria-live="polite">
          {abilities(run, adapters)}
        </p>
      )}
      <Input label="Folder to run in, from the top of the project" value={run.folder ?? ""} onInput={(folder) => set({ folder: folder || undefined })} />
      <Input label="Env file in this folder" value={run.envFile ?? ""} onInput={(envFile) => set({ envFile: envFile || undefined })} />
      <TextArea label="Environment variables, one NAME=value a line" rows={3} value={envLines} onInput={setEnvLines} error={"error" in env ? env.error : undefined} />
      <p class="muted">The env file is read each time the configuration runs, tests or debugs. The variables here are set over it.</p>
    </Dialog>
  );
}

export function RunsTab() {
  const app = useApp();
  const { runs, runsUnreadable, lastRun, projectId } = useAppPick("runs", "runsUnreadable", "lastRun", "projectId", "conn");
  const { adapters } = useStore(app.desk.debug.store);
  const keys = useKeys();
  const [editing, setEditing] = useState<RunConfig>();
  if (!projectId) return <Placeholder>Open a project to run its commands.</Placeholder>;
  return (
    <div class="page">
      <h2 class="page-title">Run configurations</h2>
      <p class="muted">
        Each runs its command in a new terminal, in the checkout open now. {keys("rerun")} runs the last one again.
      </p>
      {runsUnreadable && (
        <Banner tone="warning" title="Your run configurations could not be read">
          <p>
            Flockdeck started without them. The file is kept at <code>{runsUnreadable}</code>.
          </p>
          <Button small onClick={() => void app.desk.runs.told()}>
            OK
          </Button>
        </Banner>
      )}
      {runs.length === 0 ? (
        <Placeholder>No run configurations yet. A run configuration is a command to run in the project, such as a build or a server. Add one with New run configuration.</Placeholder>
      ) : (
        <table class="table">
          <thead>
            <tr>
              <th>Name</th>
              <th>Command</th>
              <th>Folder</th>
              <th>
                <span class="sr">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {runs.map((r) => (
              <tr key={r.id}>
                <td>
                  {r.name}
                  {lastRun?.projectId === projectId && lastRun.id === r.id && <span class="muted"> (last run)</span>}
                </td>
                <td>
                  <code>{app.watchOnly ? "Hidden from a watching device" : r.command}</code>
                  {envSummary(r) && <div class="muted">{visible(envSummary(r))}</div>}
                </td>
                <td>{r.folder || "top"}</td>
                <td class="table-actions">
                  <OwnerButton small label={`Run ${r.name}`} onClick={() => void app.desk.runs.start(r)}>
                    Run
                  </OwnerButton>
                  <OwnerButton small label={`Run ${r.name} in the test runner`} disabledReason={whyNoTests(r)} onClick={() => void app.desk.tests.start(r)}>
                    Test
                  </OwnerButton>
                  <OwnerButton small label={`Run ${r.name} with coverage`} disabledReason={whyNoCoverage(r)} onClick={() => void app.desk.tests.start(r, undefined, true)}>
                    Coverage
                  </OwnerButton>
                  <OwnerButton small label={`Debug ${r.name}`} disabledReason={whyNoDebug(r, adapters)} onClick={() => void app.desk.debug.start(r)}>
                    Debug
                  </OwnerButton>
                  <OwnerButton small label={`Edit ${r.name}`} onClick={() => setEditing(r)}>
                    Edit
                  </OwnerButton>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div class="actions">
        <OwnerButton onClick={() => setEditing(blank)}>
          New run configuration
        </OwnerButton>
      </div>
      <ScriptOffers />
      {editing && <RunDialog run={editing} done={() => setEditing(undefined)} />}
    </div>
  );
}

/** How each kind of offer is headed and introduced, and what its second column is. */
const sources: { source: OfferSource; title: string; text: string; column: string }[] = [
  { source: "package.json", title: "From package.json", text: "Scripts in this folder's package.json. Add one to make it a run configuration.", column: "In package.json" },
  { source: "Makefile", title: "From the Makefile", text: "Targets of this folder's Makefile. Add one to make it a run configuration.", column: "Recipe" },
  { source: "Go", title: "Go programs", text: "Folders with a Go program's func main. Add one to run it with go run.", column: "File" },
];

/**
 * The checkout's package.json scripts, Makefile targets and Go programs that
 * are not configurations yet, each added with one click. What each runs is
 * shown as the file has it, with the command the configuration will run.
 */
function ScriptOffers() {
  const app = useApp();
  const { runs, projectId, checkout, repos } = useAppPick("runs", "projectId", "checkout", "repos");
  // A folder of repositories offers the scripts of each one's package.json.
  const folders = !checkout && severalRepos(repos) ? repos.map((r) => r.path) : [""];
  // A Watch device sees no commands, so it is offered none to add.
  const offers = useLoad(() => loadScriptOffers(app.transport, { projectId: projectId!, checkout }, runs, folders), [projectId, checkout, runs, folders.join("\n")], { skip: !projectId || app.watchOnly });
  const [said, setSaid] = useState("");
  const add = (o: ScriptOffer) =>
    void app.attempt(async () => {
      await app.desk.runs.save({ id: "", name: o.name, command: o.command, ...(o.folder ? { folder: o.folder } : {}) });
      setSaid(`Added ${o.name}.`);
    });
  const all = offers.value ?? [];
  return (
    <>
      {sources.map(({ source, title, text, column }) => {
        const list = all.filter((o) => o.source === source);
        return list.length === 0 ? null : (
        <section key={source} aria-label={title}>
          <h3>{title}</h3>
          <p class="muted">{text}</p>
          <table class="table">
            <thead>
              <tr>
                <th>{source === "Go" ? "Program" : source === "Makefile" ? "Target" : "Script"}</th>
                <th>{column}</th>
                <th>Runs</th>
                <th>
                  <span class="sr">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {list.map((o) => (
                <tr key={o.folder + "\n" + o.script}>
                  <td>{visible(o.name)}</td>
                  <td>
                    <code>{visible(o.body)}</code>
                    {o.around.map((a) => (
                      <div key={a.script} class="muted">
                        With {visible(a.script)}: <code>{visible(a.body)}</code>
                      </div>
                    ))}
                  </td>
                  <td>
                    <code>{visible(o.command)}</code>
                  </td>
                  <td class="table-actions">
                    <OwnerButton small label={`Add ${visible(o.name)}`} onClick={() => add(o)}>
                      Add
                    </OwnerButton>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
        );
      })}
      <Announce text={said} />
    </>
  );
}
