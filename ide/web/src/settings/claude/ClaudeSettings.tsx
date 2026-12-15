// Claude and API keys.
import { useState } from "preact/hooks";
import type { Key } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, Input, Placeholder, Select, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { Row } from "../Row.tsx";
import { nameError, statusText, usedBy } from "./model.ts";
import { signedOut } from "../../claude/blocker.ts";
import { setupURL } from "../../sessions/model.ts";
import { signInCommand } from "../../app/controller.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { ownerOnly } from "../../devices/model.ts";

/** When a saved key is used: sessions read their keys as they start. */
export const keyTakesEffect = "Sessions started after you save use it. Running sessions keep the key they had until they restart.";

function KeyDialog(p: { replace?: Key | undefined; done: (keys?: Key[]) => void }) {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  const [name, setName] = useState(p.replace?.name ?? "ANTHROPIC_API_KEY");
  const [project, setProject] = useState(p.replace?.projectId ?? projectId ?? "");
  const [value, setValue] = useState("");
  const saving = useAction();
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
      <Input label="Key" secret value={value} onInput={setValue} />
      <Select
        label="Use for"
        value={project}
        options={projects.map((x) => ({ value: x.id, label: x.name }))}
        onInput={setProject}
        disabled={!!p.replace}
      />
      <span class="muted">Stored on {app.machine}. It is not shown again. {keyTakesEffect}</span>
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </Dialog>
  );
}

export function ClaudeSettings() {
  const app = useApp();
  const { projects = [] } = useAppPick("projects", "conn");
  const claude = useLoad(() => app.transport.call("claude.status", {}), [], { skip: app.watchOnly });
  const keyList = useLoad(() => app.transport.call("keys.list", {}).then((r) => r.keys), [], { skip: app.watchOnly });
  const [status, keys] = [claude.value, keyList.value];
  const [adding, setAdding] = useState<{ replace?: Key }>();
  const error = keyList.error ?? claude.error;

  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;


  // The host's own terminal, where Claude asks for what it needs.
  const run = async (command: string) => {
    app.showPane("terminal");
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
      <h3>Sign-in</h3>
      <Row
        label={`Claude Code on ${app.machine}`}
        help={
          status?.installed && (
            <OwnerButton variant="link" onClick={() => void run(signInCommand)}>
              {signedOut(status) ? "Sign in" : "Sign in again"}
            </OwnerButton>
          )
        }
      >
        {status?.installed && <span class={"dot dot-" + (signedOut(status) ? "failed" : "finished")} aria-hidden="true" />}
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
                    Remove...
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
