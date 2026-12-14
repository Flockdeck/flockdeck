// The roles table and the dialog that makes or changes one.
import { useState } from "preact/hooks";
import type { AgentRole, Provider } from "../../../../proto/ts/proto.ts";
import { Button, Checkbox, Dialog, Input, Select, TextArea, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { modelOptions } from "../../sessions/model.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { isAnthropic, providerName, providerOptions } from "../../providers/model.ts";
import { useProviders } from "../../providers/state.ts";

const blank: AgentRole = { id: "", name: "", maySpawn: false, briefing: "" };

function RoleDialog(p: { role: AgentRole; done: (roles?: AgentRole[]) => void }) {
  const app = useApp();
  const [role, setRole] = useState(p.role);
  const saving = useAction();
  const providers = useProviders();
  const set = (patch: Partial<AgentRole>) => setRole((r) => ({ ...r, ...patch }));
  const save = () => saving.run(async () => p.done((await app.transport.call("team.roles.save", role)).roles));
  const remove = () => {
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete role ${p.role.name}?`,
        text: "Running sessions keep their briefing.",
        action: "Delete role",
        busy: "Deleting...",
        danger: true,
        run: async () => p.done((await app.transport.call("team.roles.delete", { id: p.role.id })).roles),
      },
    });
    p.done();
  };
  return (
    <Dialog
      title={p.role.id ? "Edit role" : "New role"}
      onCancel={() => p.done()}
      actions={
        <>
          <Button
            variant="primary"
            disabledReason={saving.busy ? "Saving..." : !role.name.trim() ? "Name the role" : undefined}
            onClick={() => void save()}
          >
            Save
          </Button>
          {p.role.id && (
            <Button variant="danger" onClick={remove}>
              Delete role...
            </Button>
          )}
          <Button onClick={() => p.done()}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={role.name} onInput={(name) => set({ name })} error={saving.error} />
      {providers.length > 1 && (
        <Select
          label="Provider"
          value={role.provider ?? ""}
          options={providerOptions(providers, "The project's")}
          onInput={(provider) => set({ provider: provider || undefined })}
        />
      )}
      {isAnthropic(role.provider) ? (
        <Select label="Model" value={role.model ?? ""} options={modelOptions(role.model)} onInput={(model) => set({ model: model || undefined })} />
      ) : (
        <p class="muted">Sessions of this role run the model {providerName(providers, role.provider)} is set to.</p>
      )}
      <Checkbox label="Can start helpers" checked={role.maySpawn} onChange={(maySpawn) => set({ maySpawn })} />
      <TextArea label="Briefing" value={role.briefing} onInput={(briefing) => set({ briefing })} />
    </Dialog>
  );
}

/** What a role's sessions run on, in its row. */
const roleRuns = (r: AgentRole, providers: readonly Pick<Provider, "id" | "name">[]) =>
  isAnthropic(r.provider) ? (r.model || "default") + (r.provider ? ", Anthropic" : "") : providerName(providers, r.provider);

export function Roles() {
  const app = useApp();
  useAppPick("conn");
  const providers = useProviders();
  const list = useLoad(() => app.transport.call("team.roles.list", {}).then((r) => r.roles), [], { skip: app.watchOnly });
  const roles = list.value;
  const [editing, setEditing] = useState<AgentRole>();
  if (app.watchOnly) return null;
  return (
    <>
      <b>Roles</b>
      {list.error && <ErrorText>{list.error}</ErrorText>}
      {!!roles?.length && (
        <table class="table">
          <thead>
            <tr>
              <th>Role</th>
              <th>Runs on</th>
              <th>Can start helpers</th>
              <th>Briefing</th>
              <th>
                <span class="sr">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {roles.map((r) => (
              <tr key={r.id}>
                <td>{r.name}</td>
                <td>{roleRuns(r, providers)}</td>
                <td>{r.maySpawn ? "yes" : "no"}</td>
                <td class="ellipsis" title={r.briefing}>
                  {r.briefing.split("\n")[0]}
                </td>
                <td class="table-actions">
                  <OwnerButton small onClick={() => setEditing(r)}>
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
          New role
        </OwnerButton>
      </div>
      {editing && (
        <RoleDialog
          role={editing}
          done={(r) => {
            if (r) list.set(r);
            setEditing(undefined);
          }}
        />
      )}
    </>
  );
}
