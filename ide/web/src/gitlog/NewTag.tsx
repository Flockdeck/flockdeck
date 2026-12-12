// The New tag dialog: a name, and a message for an annotated tag.
import { useState } from "preact/hooks";
import { Button, Dialog, ErrorText, Input, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { visible } from "../app/text.ts";
import { shortId } from "./model.ts";
import { OwnerButton } from "../app/owner.tsx";

export interface NewTagSpec {
  checkout: string;
  commit: string;
}

export function NewTagDialog({ spec, close }: { spec: NewTagSpec; close: () => void }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const [name, setName] = useState("");
  const [message, setMessage] = useState("");
  const run = useAction();
  const create = () =>
    run.run(async () => {
      await app.transport.call("vcs.tagCreate", { projectId: projectId!, checkout: spec.checkout, name, commit: spec.commit, ...(message.trim() ? { message } : {}) });
      app.say(`Tagged ${shortId(spec.commit)} as ${visible(name)}.`);
      close();
    });
  return (
    <Dialog
      title={`New tag on ${shortId(spec.commit)}`}
      onCancel={close}
      actions={
        <>
          <Button onClick={close}>Cancel</Button>
          <OwnerButton variant="primary" disabledReason={name.trim() ? undefined : "Name the tag"} busyLabel={run.busy ? "Creating..." : undefined} onClick={() => void create()}>
            Create
          </OwnerButton>
        </>
      }
    >
      <Input label="Tag name" value={name} onInput={setName} />
      <TextArea label="Message (makes an annotated tag)" rows={3} value={message} onInput={setMessage} />
      <p class="muted">Without a message the tag is lightweight. Push it from Branches.</p>
      {run.error && <ErrorText>{run.error}</ErrorText>}
    </Dialog>
  );
}
