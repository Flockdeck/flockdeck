// The roles table and the dialog that makes or changes one (x-role).
import { useEffect, useState } from "preact/hooks";
import type { AgentRole } from "../../../../proto/ts/proto.ts";
import { Button, Checkbox, Dialog, Input, Select, TextArea } from "../../controls/index.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { models } from "../../sessions/new/NewSession.tsx";

const blank: AgentRole = { id: "", name: "", maySpawn: false, briefing: "" };

function RoleDialog(p: { role: AgentRole; done: (roles?: AgentRole[]) => void }) {
  const app = useApp();
  const [role, setRole] = useState(p.role);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const set = (patch: Partial<AgentRole>) => setRole((r) => ({ ...r, ...patch }));
  const act = async (f: () => Promise<{ roles: AgentRole[] }>) => {
    setSaving(true);
    setError(undefined);
    try {
      p.done((await f()).roles);
    } catch (e) {
      setError((e as Error).message);
      setSaving(false);
    }
  };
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
  const options = models.some((m) => m.value === (role.model ?? "")) ? models : [...models, { value: role.model!, label: role.model! }];
  return (
    <Dialog
      title={p.role.id ? "Edit role" : "New role"}
      onCancel={() => p.done()}
      actions={
        <>
          <Button
            variant="primary"
            disabledReason={saving ? "Saving..." : !role.name.trim() ? "Name the role" : undefined}
            onClick={() => void act(() => app.transport.call("team.roles.save", role))}
          >
            Save
          </Button>
          {p.role.id && (
            <Button variant="danger" onClick={remove}>
              Delete role
            </Button>
          )}
          <Button onClick={() => p.done()}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={role.name} onInput={(name) => set({ name })} error={error} />
      <Select label="Model" value={role.model ?? ""} options={options} onInput={(model) => set({ model: model || undefined })} />
      <Checkbox label="May spawn" checked={role.maySpawn} onChange={(maySpawn) => set({ maySpawn })} />
      <TextArea label="Briefing" value={role.briefing} onInput={(briefing) => set({ briefing })} />
    </Dialog>
  );
}

export function Roles() {
  const app = useApp();
  const { conn } = useAppState();
  const [roles, setRoles] = useState<AgentRole[]>();
  const [editing, setEditing] = useState<AgentRole>();
  const [error, setError] = useState<string>();
  const why = app.readOnly ? "Not available while read only" : undefined;
  useEffect(() => {
    if (conn.status !== "connected" || app.watchOnly) return;
    app.transport.call("team.roles.list", {}).then(
      (r) => setRoles(r.roles),
      (e: Error) => setError(e.message),
    );
  }, [conn.status]);
  if (app.watchOnly) return null;
  return (
    <>
      <b>Roles</b>
      {error && <div class="field-error">{error}</div>}
      {!!roles?.length && (
        <table class="table">
          <thead>
            <tr>
              <th>Role</th>
              <th>Model</th>
              <th>May spawn</th>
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
                <td>{r.model || "default"}</td>
                <td>{r.maySpawn ? "yes" : "no"}</td>
                <td class="ellipsis" title={r.briefing}>
                  {r.briefing.split("\n")[0]}
                </td>
                <td class="table-actions">
                  <Button small disabledReason={why} onClick={() => setEditing(r)}>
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
          New role
        </Button>
      </div>
      {editing && (
        <RoleDialog
          role={editing}
          done={(r) => {
            if (r) setRoles(r);
            setEditing(undefined);
          }}
        />
      )}
    </>
  );
}
