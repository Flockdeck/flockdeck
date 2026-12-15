// New scratch file: its language, or plain text, and a name.
import { useState } from "preact/hooks";
import { Button, Dialog, ErrorText, Input, Select } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { nameError } from "../files/ops.ts";
import { ScratchCheckout } from "./model.ts";
import { scratchLanguages, scratchName } from "./languages.ts";

export function NewScratchDialog({ close }: { close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const [lang, setLang] = useState(scratchLanguages[0]!.id);
  const [name, setName] = useState("");
  const run = useAction();
  const language = scratchLanguages.find((l) => l.id === lang) ?? scratchLanguages[0]!;
  const problem = name.trim() ? nameError(name.trim(), []) : undefined;
  const create = () =>
    run.run(async () => {
      const place = { projectId: projectId!, checkout: ScratchCheckout };
      const listed = await app.transport.call("files.tree", { ...place, path: "" });
      const path = scratchName(name, language, listed.entries.map((e) => e.name));
      await app.transport.call("files.create", { ...place, path, kind: "file" });
      app.scratchMade(path);
      close();
    });
  return (
    <Dialog
      title="New scratch file"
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
      <p class="muted">Scratch files belong to the project and are kept by Flockdeck, outside the project folder and git.</p>
      <Select label="Language" value={lang} options={scratchLanguages.map((l) => ({ value: l.id, label: l.label }))} onInput={setLang} />
      <Input label="Name (optional)" value={name} onInput={setName} />
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
