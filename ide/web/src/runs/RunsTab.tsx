// The run configurations of a project: each runs its command in a shell of the dock.
import { useState } from "preact/hooks";
import { whyNoDebug } from "../debug/debug.ts";
import { whyNoTests } from "../testing/tests.ts";
import type { RunConfig } from "../../../proto/ts/proto.ts";
import { Banner, Button, Dialog, Input, Placeholder } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick, useKeys } from "../app/ctx.ts";

const blank: RunConfig = { id: "", name: "", command: "" };

function RunDialog(p: { run: RunConfig; done: () => void }) {
  const app = useApp();
  const [run, setRun] = useState(p.run);
  const saving = useAction();
  const set = (patch: Partial<RunConfig>) => setRun((r) => ({ ...r, ...patch }));
  const save = () => saving.run(async () => (await app.runs.save(run), p.done()));
  const remove = () => {
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${p.run.name}?`,
        text: "Its shell stays open if it is running.",
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: () => app.runs.remove(p.run.id),
      },
    });
    p.done();
  };
  const missing = !run.name.trim() ? "Name the configuration" : !run.command.trim() ? "Write the command" : undefined;
  return (
    <Dialog
      title={p.run.id ? "Edit run configuration" : "New run configuration"}
      onCancel={p.done}
      actions={
        <>
          <Button variant="primary" disabledReason={saving.busy ? "Saving..." : missing} onClick={() => void save()}>
            Save
          </Button>
          {p.run.id && (
            <Button variant="danger" onClick={remove}>
              Delete
            </Button>
          )}
          <Button onClick={p.done}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={run.name} onInput={(name) => set({ name })} error={saving.error} />
      <Input label="Command" value={run.command} onInput={(command) => set({ command })} />
      <Input label="Folder in the checkout" value={run.folder ?? ""} onInput={(folder) => set({ folder: folder || undefined })} />
    </Dialog>
  );
}

export function RunsTab() {
  const app = useApp();
  const { runs, runsUnreadable, lastRun, projectId } = useAppPick("runs", "runsUnreadable", "lastRun", "projectId", "conn");
  const keys = useKeys();
  const [editing, setEditing] = useState<RunConfig>();
  const why = app.whyReadOnly;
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
          <Button small onClick={() => void app.runs.told()}>
            OK
          </Button>
        </Banner>
      )}
      {runs.length === 0 ? (
        <Placeholder>No run configurations yet.</Placeholder>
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
                </td>
                <td>{r.folder || "top"}</td>
                <td class="table-actions">
                  <Button small label={`Run ${r.name}`} disabledReason={why} onClick={() => void app.runs.start(r)}>
                    Run
                  </Button>
                  <Button small label={`Run ${r.name} in the test runner`} disabledReason={why ?? whyNoTests(r)} onClick={() => void app.tests.start(r)}>
                    Test
                  </Button>
                  <Button small label={`Debug ${r.name}`} disabledReason={why ?? whyNoDebug(r)} onClick={() => void app.debug.start(r)}>
                    Debug
                  </Button>
                  <Button small label={`Edit ${r.name}`} disabledReason={why} onClick={() => setEditing(r)}>
                    Edit
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div class="actions">
        <Button disabledReason={why} onClick={() => setEditing(blank)}>
          New run configuration
        </Button>
      </div>
      {editing && <RunDialog run={editing} done={() => setEditing(undefined)} />}
    </div>
  );
}
