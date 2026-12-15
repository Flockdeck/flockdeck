// What a project's or a role's new sessions run on: the provider, and the
// model where that is Anthropic. The desk's Settings and role dialog and the
// phone's More draw the same fields and make the same calls.
import type { AgentRole, Project, Provider } from "../../../proto/ts/proto.ts";
import { Select } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { modelOptions } from "../sessions/model.ts";
import { isAnthropic, providerName, providerOptions } from "./model.ts";
import { ProjectProviderSelect } from "./ProjectProvider.tsx";

/** What the model choice means: the empty choice, and that it is for new sessions only. */
export const modelHint =
  "Claude's own default is the model Claude Code picks for your account, or the one its own settings name. Sessions already running keep the model they started with.";

/** A project's provider and model for new sessions, each saved as it is chosen. save runs a call with the caller's busy state and error. */
export function ProjectRunsOn(p: { project: Project; providers: readonly Provider[]; save: (call: () => Promise<unknown>) => void; addHint: string }) {
  const app = useApp();
  const { project, providers } = p;
  return (
    <>
      <ProjectProviderSelect project={project} providers={providers} save={p.save} addHint={p.addHint} />
      {isAnthropic(project.provider) ? (
        <Select
          label="Model for new sessions"
          hint={modelHint}
          value={project.model ?? ""}
          options={modelOptions(project.model)}
          onInput={(model) => p.save(async () => app.replaceProject(await app.transport.call("settings.setModel", { projectId: project.id, model })))}
          disabled={app.readOnly}
        />
      ) : (
        <p class="muted">New sessions run the model {providerName(providers, project.provider)} is set to, unless a session names another.</p>
      )}
    </>
  );
}

/** A role's provider and model, changed in a form the caller saves. */
export function RoleRunsOn(p: { role: Pick<AgentRole, "provider" | "model">; providers: readonly Provider[]; set: (patch: Pick<AgentRole, "provider" | "model">) => void }) {
  const { role, providers } = p;
  return (
    <>
      {providers.length > 1 && (
        <Select label="Provider" value={role.provider ?? ""} options={providerOptions(providers, "The project's")} onInput={(provider) => p.set({ provider: provider || undefined })} />
      )}
      {isAnthropic(role.provider) ? (
        <Select label="Model" value={role.model ?? ""} options={modelOptions(role.model)} onInput={(model) => p.set({ model: model || undefined })} />
      ) : (
        <p class="muted">Sessions of this role run the model {providerName(providers, role.provider)} is set to.</p>
      )}
    </>
  );
}

/** What a role's sessions run on, in a line. */
export const roleRuns = (r: Pick<AgentRole, "provider" | "model">, providers: readonly Pick<Provider, "id" | "name">[]) =>
  isAnthropic(r.provider) ? (r.model || "default") + (r.provider ? ", Anthropic" : "") : providerName(providers, r.provider);
