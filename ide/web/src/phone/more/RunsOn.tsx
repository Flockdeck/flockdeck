// The open project's section of More: what its new sessions and its roles'
// run on, the provider and the model, changed from the phone as from the
// desk's Settings, with the same fields and calls. For when Claude runs out
// away from the desk. A Watch device sees it, unchanged.
import { useState } from "preact/hooks";
import type { AgentRole } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { ownerOnly } from "../../devices/model.ts";
import { isAnthropic } from "../../providers/model.ts";
import { ProjectRunsOn, RoleRunsOn, roleRuns } from "../../providers/RunsOn.tsx";
import { useProviders } from "../../providers/state.ts";
import { whyNoProviders } from "../../providers/ProviderActions.tsx";
import { ReadFailed } from "../../app/ReadFailed.tsx";

/** What a Watch device is told the project runs on: it cannot read the providers' names. */
export const watchRunsText = (p: { provider?: string; model?: string }) =>
  isAnthropic(p.provider) ? `New sessions run on Anthropic, ${p.model ? `the model ${p.model}` : "Claude's own default model"}.` : "New sessions run on another provider.";

export function RunsOn() {
  const app = useApp();
  useAppPick("projects", "projectId", "conn");
  const project = app.project;
  const providers = useProviders();
  const saving = useAction();
  const roles = useLoad(() => app.transport.call("team.roles.list", {}).then((r) => r.roles), [], { skip: app.watchOnly || !!whyNoProviders(app) });
  const [editing, setEditing] = useState<AgentRole>();
  if (!project) return null;
  if (app.watchOnly)
    return (
      <>
        <h2 class="phone-section">{project.name}</h2>
        <p class="more-pad muted">{watchRunsText(project)}</p>
        <p class="more-pad muted">{ownerOnly}: change what it runs on.</p>
      </>
    );
  const cannot = whyNoProviders(app);
  return (
    <>
      <h2 class="phone-section">{project.name}</h2>
      {cannot ? (
        <p class="more-pad muted">{cannot}</p>
      ) : (
        <>
          <div class="more-pad">
            <ProjectRunsOn project={project} providers={providers} save={(call) => void saving.run(call)} addHint="Add a local model or another service under Providers." />
            {saving.error && <ErrorText>{saving.error}</ErrorText>}
            <ReadFailed load={roles} />
          </div>
          {roles.value?.map((r) => (
            <button key={r.id} type="button" class="phone-row" onClick={() => setEditing(r)}>
              <span class="phone-row-text">
                <b>{r.name}</b>
                <span class="muted">role, runs on {roleRuns(r, providers)}</span>
              </span>
              <span aria-hidden="true">›</span>
            </button>
          ))}
        </>
      )}
      {editing && (
        <RoleRunsDialog
          role={editing}
          done={(list) => {
            if (list) roles.set(list);
            setEditing(undefined);
          }}
        />
      )}
    </>
  );
}

/** A role's provider and model, saved with the rest of the role as it is. */
function RoleRunsDialog(p: { role: AgentRole; done: (roles?: AgentRole[]) => void }) {
  const app = useApp();
  const providers = useProviders();
  const [role, setRole] = useState(p.role);
  const saving = useAction();
  const save = () => saving.run(async () => p.done((await app.transport.call("team.roles.save", role)).roles));
  return (
    <Dialog
      title={`${p.role.name} runs on`}
      onCancel={() => p.done()}
      actions={
        <>
          <Button variant="primary" busyLabel={saving.busy ? "Saving..." : undefined} onClick={() => void save()}>
            Save
          </Button>
          <Button onClick={() => p.done()}>Cancel</Button>
        </>
      }
    >
      <RoleRunsOn role={role} providers={providers} set={(patch) => setRole((r) => ({ ...r, ...patch }))} />
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </Dialog>
  );
}
