// A model typed by name, with the models the provider's server lists offered
// as it is typed. The host reads the list; the browser never calls the server.
import { useState } from "preact/hooks";
import { Button, ErrorText, Input } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";

/**
 * providerId is the saved provider whose server lists models; without one,
 * there is nothing to ask yet. hint says what an empty field means.
 */
export function ModelField(p: { label?: string; providerId: string | undefined; value: string; onInput: (model: string) => void; hint?: string; error?: string }) {
  const app = useApp();
  const [listed, setListed] = useState<string[]>();
  const reading = useAction();
  const read = () =>
    reading.run(async () => {
      const { models } = await app.transport.call("providers.models", { id: p.providerId! });
      setListed(models);
    });
  const why = !p.providerId ? "Save the provider first" : app.whyReadOnly;
  return (
    <div class="model-field">
      <Input label={p.label ?? "Model"} value={p.value} onInput={p.onInput} suggestions={listed} hint={p.hint} error={p.error} />
      <div class="actions">
        <Button small variant="link" disabledReason={why} busyLabel={reading.busy ? "Reading..." : undefined} onClick={() => void read()}>
          List the server's models
        </Button>
        {listed && <span class="muted">{listed.length ? `${listed.length} offered as you type` : "The server lists no models"}</span>}
      </div>
      {reading.error && <ErrorText as="span">{reading.error}</ErrorText>}
    </div>
  );
}
