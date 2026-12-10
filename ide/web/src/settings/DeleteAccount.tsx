// Deleting the relay account, at the foot of Settings > Remote and account.
// The relay refuses while a subscription runs, since deleting the account
// does not cancel it, so the button says so instead of asking.
import { useState } from "preact/hooks";
import type { RelayAccount } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Input } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { sentence } from "../app/text.ts";
import { Row } from "./Row.tsx";
import { confirmDelete, deleteAccountText } from "./model.ts";

export function DeleteAccount({ account, local, onDeleted }: { account: RelayAccount; local: boolean; onDeleted: () => void }) {
  const app = useApp();
  const [asking, setAsking] = useState(false);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<string>();
  const close = () => {
    setAsking(false);
    setTyped("");
    setFailed(undefined);
  };
  const remove = () => {
    setBusy(true);
    setFailed(undefined);
    app.transport
      .call("remote.deleteAccount", { confirm: typed.trim() })
      .then(
        () => (close(), onDeleted()),
        (e: Error) => setFailed(sentence(e.message)),
      )
      .finally(() => setBusy(false));
  };
  return (
    <>
      <Row label="Delete account">
        <Button
          small
          variant="danger"
          disabled={app.readOnly}
          disabledReason={account.subscribed ? "Cancel the subscription from Billing first" : undefined}
          onClick={() => setAsking(true)}
        >
          Delete account
        </Button>
      </Row>
      {account.subscribed && (
        <p class="muted">Deleting the account does not cancel the subscription. Cancel it from Billing first. The account can be deleted once the period you paid for has ended.</p>
      )}
      {asking && (
        <Dialog
          title="Delete the relay account?"
          onCancel={close}
          actions={
            <>
              <Button
                variant="primary-danger"
                busyLabel={busy ? "Deleting..." : undefined}
                disabledReason={typed.trim() === confirmDelete ? undefined : `Type ${confirmDelete} first`}
                onClick={remove}
              >
                Delete account
              </Button>
              <Button initialFocus onClick={close}>
                Cancel
              </Button>
            </>
          }
        >
          {deleteAccountText(account, app.machine, local).map((line) => (
            <p key={line}>{line}</p>
          ))}
          <Input label={`Type ${confirmDelete} to confirm`} value={typed} onInput={setTyped} />
          {failed && <ErrorText as="p">{failed}</ErrorText>}
        </Dialog>
      )}
    </>
  );
}
