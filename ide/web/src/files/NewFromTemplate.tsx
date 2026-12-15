// New file from a template: what it starts from, and its name.
import { useState } from "preact/hooks";
import { Button, Dialog, ErrorText, Input, Select } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useStore } from "../app/store.ts";
import { fileName, goPackage, starters } from "./newfile.ts";
import { nameError } from "./ops.ts";
import { join } from "./paths.ts";
import { OwnerButton } from "../app/owner.tsx";

export interface NewFromTemplateSpec {
  checkout: string;
  /** The folder the file goes in, and the names already there. */
  dir: string;
  taken: string[];
  created: (path: string) => void;
}

export function NewFromTemplateDialog({ spec, close }: { spec: NewFromTemplateSpec; close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const { mine } = useStore(app.desk.templates.store);
  const list = starters(mine);
  const [id, setId] = useState(list[0]!.id);
  const [name, setName] = useState("");
  const run = useAction();
  const starter = list.find((s) => s.id === id) ?? list[0]!;
  const file = name.trim() ? fileName(name.trim(), starter) : "";
  const problem = file ? nameError(file, spec.taken) : "Name the file";
  const create = () =>
    run.run(async () => {
      const path = join(spec.dir, file);
      await app.transport.call("files.create", { projectId: projectId!, checkout: spec.checkout, path, kind: "file", content: starter.text(file, goPackage(spec.dir)) });
      spec.created(path);
      close();
    });
  return (
    <Dialog
      title="New file from a template"
      onCancel={close}
      actions={
        <>
          <Button onClick={close}>Cancel</Button>
          <OwnerButton variant="primary" disabledReason={problem} busyLabel={run.busy ? "Creating..." : undefined} onClick={() => void create()}>
            Create
          </OwnerButton>
        </>
      }
    >
      <Select label="Template" value={id} options={list.map((s) => ({ value: s.id, label: s.label }))} onInput={setId} />
      <Input label="Name" value={name} onInput={setName} />
      {file && <p class="muted">Creates {join(spec.dir, file)}.</p>}
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
