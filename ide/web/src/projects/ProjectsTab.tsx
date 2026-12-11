// Open a folder, switch, rename and close.
import { useState } from "preact/hooks";
import { Button, Input } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { copyItem, useMenu } from "../app/bits.tsx";
import type { Session } from "../../../proto/ts/proto.ts";
import { waiting } from "../sessions/model.ts";
import { raiseText } from "../devices/model.ts";
import { visible } from "../app/text.ts";

/** A field for a folder's path, and Open. The phone's Start uses it too. */
export function OpenFolder(p: { label: string }) {
  const app = useApp();
  useAppPick("conn");
  const [path, setPath] = useState("");
  const opening = useAction();
  const submit = async (e: Event) => {
    e.preventDefault();
    if (!path.trim()) return;
    await opening.run(async () => {
      const failed = await app.openProject(path);
      if (failed) throw new Error(failed);
      // The list shows it now, and the field is ready for the next one.
      setPath("");
    });
  };
  const why = app.whyReadOnly ?? (path.trim() ? undefined : "Enter a folder path");
  return (
    <form class="open-folder" onSubmit={submit}>
      <Input label={p.label} value={path} onInput={setPath} error={opening.error} disabled={app.readOnly} />
      <Button submit variant="primary" disabledReason={opening.busy ? undefined : why} busyLabel={opening.busy ? "Opening..." : undefined}>
        Open
      </Button>
    </form>
  );
}

function SessionCount({ sessions }: { sessions: Session[] }) {
  const n = waiting(sessions).length;
  return (
    <>
      {sessions.length}
      {n > 0 && (
        <>
          , <span class="is-waiting">{n} waiting</span>
        </>
      )}
    </>
  );
}

export function ProjectsTab() {
  const app = useApp();
  const { projects = [], sessions = [], projectId } = useAppPick("projects", "sessions", "projectId", "conn");
  const why = app.whyReadOnly;
  const menu = useMenu();
  const rename = (id: string, name: string) =>
    app.store.set({ dialog: { kind: "rename", title: "Rename project", value: name, run: (n) => app.renameProject(id, n) } });
  return (
    <div class="page">
      {menu.node}
      <OpenFolder label="Open a folder" />
      <table class="table">
        <thead>
          <tr>
            <th>Project</th>
            <th>Path</th>
            <th>Sessions</th>
            <th>
              <span class="sr">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {projects.map((x) => (
            <tr
              key={x.id}
              class={x.id === projectId ? "is-current" : undefined}
              onContextMenu={(e) =>
                menu.open(e, [
                  { label: "Open", run: () => app.switchProject(x.id) },
                  { label: "Rename...", disabled: !!why, run: () => rename(x.id, x.name) },
                  { label: "Close", disabled: !!why, run: () => void app.closeProject(x.id) },
                  copyItem("Copy path", x.root, (t) => app.say(t)),
                ])
              }
            >
              <td>
                <Button variant="link" onClick={() => app.switchProject(x.id)}>
                  {x.name}
                </Button>
              </td>
              <td>
                <code>{visible(x.root)}</code>
              </td>
              <td>
                <SessionCount sessions={sessions.filter((s) => s.projectId === x.id && s.state !== "exited")} />
              </td>
              <td class="table-actions">
                <Button small disabledReason={why} onClick={() => rename(x.id, x.name)}>
                  Rename
                </Button>
                <Button small disabledReason={why} onClick={() => void app.closeProject(x.id)}>
                  Close
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function FirstOpen() {
  const app = useApp();
  useAppPick("conn");
  // Opening a folder is the Owner's: a Watch device waits for one.
  if (app.watchOnly)
    return (
      <div class="centre first-open">
        <h1>No project is open on {app.machine}</h1>
        <p class="muted">{raiseText(app.machine)}</p>
      </div>
    );
  return (
    <div class="centre first-open">
      <h1>Open a project</h1>
      <p class="muted">Enter a folder path.</p>
      <OpenFolder label="Folder path" />
      <Button variant="link" onClick={() => void app.signIn()}>
        Sign in to Claude
      </Button>
      <a class="link" href="https://app.flockdeck.ai" target="_blank" rel="noreferrer">
        Connect to another machine
      </a>
    </div>
  );
}
