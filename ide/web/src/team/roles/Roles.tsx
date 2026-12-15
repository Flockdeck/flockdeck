// The roles table and the dialog that makes or changes one.
import { useState } from "preact/hooks";
import type { AgentRole } from "../../../../proto/ts/proto.ts";
import { Button, Checkbox, Dialog, Input, TextArea } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useLoad } from "../../app/load.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { RoleRunsOn, roleRuns } from "../../providers/RunsOn.tsx";
import { useProviders } from "../../providers/state.ts";
import { ReadFailed } from "../../app/ReadFailed.tsx";

const blank: AgentRole = { id: "", name: "", maySpawn: false, briefing: "" };

/** What the two settings of a role do, said where they are set. */
export const spawnHint = "A session in this role can start helpers to take parts of its task, each with your approval. A manager needs it.";
export const briefingHint = "Instructions every session in this role gets before its task, such as what it may change and how it reports back.";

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
      <RoleRunsOn role={role} providers={providers} set={set} />
      <Checkbox label="Can start helpers" checked={role.maySpawn} onChange={(maySpawn) => set({ maySpawn })} />
      <p class="muted">{spawnHint}</p>
      <TextArea label="Briefing" value={role.briefing} onInput={(briefing) => set({ briefing })} hint={briefingHint} />
    </Dialog>
  );
}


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
      <ReadFailed load={list} />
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
