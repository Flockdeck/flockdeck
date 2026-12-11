// Claude and API keys.
import { useId, useState } from "preact/hooks";
import type { Key } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, Input, Placeholder, Select, Switch, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { Row } from "../Row.tsx";
import { nameError, statusText, usedBy } from "./model.ts";
import { modelOptions, setupURL } from "../../sessions/model.ts";
import { signInCommand } from "../../app/controller.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { ownerOnly } from "../../devices/model.ts";

function KeyDialog(p: { replace?: Key | undefined; done: (keys?: Key[]) => void }) {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  const [name, setName] = useState(p.replace?.name ?? "ANTHROPIC_API_KEY");
  const [project, setProject] = useState(p.replace?.projectId ?? projectId ?? "");
  const [value, setValue] = useState("");
  const saving = useAction();
  const id = useId();
  const save = () => saving.run(async () => p.done((await app.transport.call("keys.set", { name, projectId: project, value })).keys));
  const why = saving.busy ? "Saving..." : !name || !value ? "Fill in the name and the key" : nameError(name);
  return (
    <Dialog
      title={p.replace ? "Replace API key" : "Add API key"}
      onCancel={() => p.done()}
      actions={
        <>
          <Button variant="primary" disabledReason={why} onClick={() => void save()}>
            {saving.busy ? "Saving..." : "Save"}
          </Button>
          <Button onClick={() => p.done()}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={name} onInput={setName} disabled={!!p.replace} error={nameError(name)} />
      <div class="field">
        <label class="field-label" for={id}>
          Key
        </label>
        <input id={id} class="input" type="password" autocomplete="off" value={value} onInput={(e) => setValue(e.currentTarget.value)} />
      </div>
      <Select
        label="Use for"
        value={project}
        options={projects.map((x) => ({ value: x.id, label: x.name }))}
        onInput={setProject}
        disabled={!!p.replace}
      />
      <span class="muted">Stored on {app.machine}. It is not shown again.</span>
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </Dialog>
  );
}

export function ClaudeSettings() {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  const claude = useLoad(() => app.transport.call("claude.status", {}), [], { skip: app.watchOnly });
  const keyList = useLoad(() => app.transport.call("keys.list", {}).then((r) => r.keys), [], { skip: app.watchOnly });
  const [status, keys] = [claude.value, keyList.value];
  const [adding, setAdding] = useState<{ replace?: Key }>();
  const modelChange = useAction();
  const error = modelChange.error ?? keyList.error ?? claude.error;
  const project = projects.find((x) => x.id === projectId);

  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;

  const setModel = (model: string) => modelChange.run(async () => app.replaceProject(await app.transport.call("settings.setModel", { projectId: projectId!, model })));

  // The host's own terminal, where Claude asks for what it needs.
  const run = async (command: string) => {
    app.store.set({ dockView: "terminal" });
    app.setSizes({ dockOpen: true });
    const id = await app.openShell();
    if (id) await app.attempt(() => app.transport.call("term.input", { id, data: command + "\r" }));
  };

  const remove = (k: Key) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${k.name}?`,
        text: `Used by ${usedBy(k, projects)}. Its next session uses the Claude sign-in. Running sessions keep the key until they restart.`,
        action: "Remove",
        busy: "Removing...",
        danger: true,
        run: async () => {
          keyList.set((await app.transport.call("keys.remove", { name: k.name, projectId: k.projectId })).keys);
        },
      },
    });

  return (
    <div class="settings-stack">
      {project && (
        <>
          <h3>Defaults per project</h3>
          <Select
            label={`${project.name} model`}
            value={project.model ?? ""}
            options={modelOptions(project.model)}
            onInput={(m) => void setModel(m)}
            disabled={app.readOnly}
          />
          <Switch
            label="Ask before a session starts a helper"
            checked={!project.spawnUnasked}
            disabledReason={app.whyReadOnly}
            onChange={(ask) => void app.attempt(async () => app.replaceProject(await app.transport.call("team.setSpawnAsk", { projectId: project.id, ask })))}
          />
        </>
      )}
      <h3>Sign-in</h3>
      <Row
        label={`Claude Code on ${app.machine}`}
        help={
          status?.installed && (
            <OwnerButton variant="link" onClick={() => void run(signInCommand)}>
              {status.signedIn === false ? "Sign in" : "Sign in again"}
            </OwnerButton>
          )
        }
      >
        {status?.installed && <span class={"dot dot-" + (status.signedIn === false ? "failed" : "finished")} aria-hidden="true" />}
        <span>{status ? statusText(status) : "checking..."}</span>
        {status && !status.installed && (
          <a href={setupURL} target="_blank" rel="noreferrer">
            Install Claude Code
          </a>
        )}
      </Row>
      {status?.installed && (
        <Row label="Update Claude Code">
          <OwnerButton small onClick={() => void run("claude update")}>
            Run in a terminal
          </OwnerButton>
        </Row>
      )}
      <h3>API keys</h3>
      {keys?.length === 0 && <Placeholder>No API keys. Claude uses its own sign-in.</Placeholder>}
      {!!keys?.length && (
        <table class="table">
          <thead>
            <tr>
              <th>Name</th>
              <th>Key</th>
              <th>Used by</th>
              <th>
                <span class="sr">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <tr key={k.projectId + k.name}>
                <td>{k.name}</td>
                <td>{k.masked}</td>
                <td>{usedBy(k, projects)}</td>
                <td class="table-actions">
                  <OwnerButton small onClick={() => setAdding({ replace: k })}>
                    Replace
                  </OwnerButton>
                  <OwnerButton small variant="danger" onClick={() => remove(k)}>
                    Remove
                  </OwnerButton>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div class="actions">
        <OwnerButton disabledReason={projects.length === 0 ? "Open a project first" : undefined} onClick={() => setAdding({})}>
          Add key
        </OwnerButton>
      </div>
      <span class="muted">A key set here overrides a subscription sign-in. Keys are never shown again after saving.</span>
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
      {adding && (
        <KeyDialog
          replace={adding.replace}
          done={(k) => {
            if (k) keyList.set(k);
            setAdding(undefined);
          }}
        />
      )}
    </div>
  );
}
