// This project: what the host keeps for the open project, apart from the
// settings of the window and the computer.
import { Button, Placeholder, Select, Switch, ErrorText } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { modelOptions } from "../sessions/model.ts";
import { hostHas } from "../app/hostcaps.ts";
import { isAnthropic, providerName, providerOptions } from "../providers/model.ts";
import { useProviders } from "../providers/state.ts";

export function ProjectSettings() {
  const app = useApp();
  useAppPick("projects", "projectId", "conn");
  const project = app.project;
  const saving = useAction();
  const providers = useProviders();
  if (!project)
    return (
      <Placeholder>
        <span>Open a project to change its settings.</span>
        <div class="actions">
          <Button small onClick={() => app.open({ kind: "projects" })}>
            Open a project
          </Button>
        </div>
      </Placeholder>
    );
  const save = (call: () => Promise<unknown>) => void saving.run(call);
  const local = !isAnthropic(project.provider);
  return (
    <div class="settings-stack">
      {hostHas(app, "providers") && (
        <Select
          label="Provider for new sessions"
          hint={providers.length > 1 ? "A session or its role can name another." : "Add a local model or another service in Settings, Providers."}
          value={project.provider || ""}
          options={providerOptions(providers.slice(1), "Anthropic")}
          onInput={(provider) => save(async () => app.replaceProject(await app.transport.call("settings.setProvider", { projectId: project.id, provider })))}
          disabled={app.readOnly}
        />
      )}
      {local ? (
        <p class="muted">New sessions run the model {providerName(providers, project.provider)} is set to, unless a session names another.</p>
      ) : (
        <Select
          label="Model for new sessions"
          hint={modelHint}
          value={project.model ?? ""}
          options={modelOptions(project.model)}
          onInput={(model) => save(async () => app.replaceProject(await app.transport.call("settings.setModel", { projectId: project.id, model })))}
          disabled={app.readOnly}
        />
      )}
      <Switch
        label="Ask before a session starts a helper"
        hint="Off, a manager session starts its helpers without asking you first."
        checked={!project.spawnUnasked}
        disabledReason={app.whyReadOnly}
        onChange={(ask) => save(async () => app.replaceProject(await app.transport.call("team.setSpawnAsk", { projectId: project.id, ask })))}
      />
      <Switch
        label="Reformat files with the language server when they are saved"
        hint="Only files whose language has a language server running."
        checked={!!project.formatOnSave}
        disabledReason={app.whyReadOnly}
        onChange={(on) => save(async () => app.replaceProject(await app.transport.call("projects.setFormatOnSave", { projectId: project.id, on })))}
      />
      <Switch
        label="Run the latest tests again when a file is saved"
        hint="The tests you ran last, in the Tests view."
        checked={!!project.rerunOnSave}
        disabledReason={app.whyReadOnly}
        onChange={(on) => void app.desk.tests.setRerunOnSave(on)}
      />
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </div>
  );
}

/** What the model choice means: the empty choice, and that it is for new sessions only. */
export const modelHint =
  "Claude's own default is the model Claude Code picks for your account, or the one its own settings name. Sessions already running keep the model they started with.";
