// Claude and API keys (set-claude, x-add-key, x-del-key).
import { useEffect, useId, useState } from "preact/hooks";
import type { ClaudeStatus, Key, Project } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, Input, Placeholder, Select, Switch } from "../../controls/index.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Row } from "../Row.tsx";
import { models } from "../../sessions/new/NewSession.tsx";
import { nameError, statusText, usedBy } from "./model.ts";

function KeyDialog(p: { replace?: Key | undefined; done: (keys?: Key[]) => void }) {
  const app = useApp();
  const { projects = [], projectId } = useAppState();
  const [name, setName] = useState(p.replace?.name ?? "ANTHROPIC_API_KEY");
  const [project, setProject] = useState(p.replace?.projectId ?? projectId ?? "");
  const [value, setValue] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const id = useId();
  const save = async () => {
    setSaving(true);
    try {
      const r = await app.transport.call("keys.set", { name, projectId: project, value });
      p.done(r.keys);
    } catch (e) {
      setError((e as Error).message);
      setSaving(false);
    }
  };
  const why = saving ? "Saving..." : !name || !value ? "Fill in the name and the key" : nameError(name);
  return (
    <Dialog
      title={p.replace ? "Replace API key" : "Add API key"}
      onCancel={() => p.done()}
      actions={
        <>
          <Button variant="primary" disabledReason={why} onClick={() => void save()}>
            {saving ? "Saving..." : "Save"}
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
      {error && (
        <div class="field-error" role="alert">
          {error}
        </div>
      )}
    </Dialog>
  );
}

export function ClaudeSettings() {
  const app = useApp();
  const { projects = [], projectId, conn } = useAppState();
  const [status, setStatus] = useState<ClaudeStatus>();
  const [keys, setKeys] = useState<Key[]>();
  const [adding, setAdding] = useState<{ replace?: Key }>();
  const [error, setError] = useState<string>();
  const why = app.readOnly ? "Not available while read only" : undefined;
  const project = projects.find((x) => x.id === projectId);

  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    const fail = (e: unknown) => setError((e as Error).message);
    app.transport.call("keys.list", {}).then((r) => setKeys(r.keys), fail);
    app.transport.call("claude.status", {}).then(setStatus, fail);
  }, [conn.status]);

  if (app.watchOnly) return <Placeholder>This device can only watch.</Placeholder>;

  const replace = (changed: Project) => app.store.set((s) => ({ projects: s.projects?.map((x) => (x.id === changed.id ? changed : x)) }));

  const setModel = async (model: string) => {
    try {
      const changed = await app.transport.call("settings.setModel", { projectId: projectId!, model });
      replace(changed);
    } catch (e) {
      setError((e as Error).message);
    }
  };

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
          setKeys((await app.transport.call("keys.remove", { name: k.name, projectId: k.projectId })).keys);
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
            options={models.some((m) => m.value === (project.model ?? "")) ? models : [...models, { value: project.model!, label: project.model! }]}
            onInput={(m) => void setModel(m)}
            disabled={app.readOnly}
          />
          <Switch
            label="Ask before a session starts a helper"
            checked={!project.spawnUnasked}
            disabled={app.readOnly}
            onChange={(ask) => void app.attempt(async () => replace(await app.transport.call("team.setSpawnAsk", { projectId: project.id, ask })))}
          />
        </>
      )}
      <h3>Sign-in</h3>
      <Row
        label={`Claude Code on ${app.machine}`}
        help={
          status?.installed && (
            <Button variant="link" disabledReason={why} onClick={() => void run("claude auth login")}>
              {status.signedIn === false ? "Sign in" : "Sign in again"}
            </Button>
          )
        }
      >
        {status?.installed && <span class={"dot dot-" + (status.signedIn === false ? "failed" : "finished")} aria-hidden="true" />}
        <span>{status ? statusText(status) : "checking..."}</span>
        {status && !status.installed && (
          <a href="https://code.claude.com/docs/en/setup" target="_blank" rel="noreferrer">
            Install Claude Code
          </a>
        )}
      </Row>
      {status?.installed && (
        <Row label="Update Claude Code">
          <Button small disabledReason={why} onClick={() => void run("claude update")}>
            Run in a terminal
          </Button>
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
                  <Button small disabledReason={why} onClick={() => setAdding({ replace: k })}>
                    Replace
                  </Button>
                  <Button small variant="danger" disabledReason={why} onClick={() => remove(k)}>
                    Remove
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div class="actions">
        <Button disabledReason={why ?? (projects.length === 0 ? "Open a project first" : undefined)} onClick={() => setAdding({})}>
          Add key
        </Button>
      </div>
      <span class="muted">A key set here overrides a subscription sign-in. Keys are never shown again after saving.</span>
      {error && (
        <div class="field-error" role="alert">
          {error}
        </div>
      )}
      {adding && (
        <KeyDialog
          replace={adding.replace}
          done={(k) => {
            if (k) setKeys(k);
            setAdding(undefined);
          }}
        />
      )}
    </div>
  );
}
