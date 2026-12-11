// Deleting the relay account, at the foot of Settings > Remote and account.
// The relay refuses while a subscription runs, since deleting the account
// does not cancel it, and the host refuses a device, so the button says why
// instead of asking.
import { useRef, useState } from "preact/hooks";
import type { RelayAccount } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Input } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { refocusWhenGone } from "../controls/opener.ts";
import { opener } from "../controls/opener.ts";
import { Row } from "./Row.tsx";
import { confirmDelete, deleteAccountText, deleteReason } from "./model.ts";

export function DeleteAccount({ account, local, onDeleted }: { account: RelayAccount; local: boolean; onDeleted: () => void }) {
  const app = useApp();
  useAppPick("conn");
  const [asking, setAsking] = useState(false);
  const [typed, setTyped] = useState("");
  const deleting = useAction();
  // The button that asked. Once the account is gone it goes too, and the focus
  // goes to the Remote access switch at the top of its page.
  const asker = useRef<HTMLElement>(undefined);
  const close = () => {
    setAsking(false);
    setTyped("");
    deleting.setError(undefined);
  };
  const remove = () =>
    void deleting.run(async () => {
      await app.transport.call("remote.deleteAccount", { confirm: typed.trim() });
      close();
      const button = asker.current;
      const page = button?.closest(".settings-rows");
      if (button) refocusWhenGone(button, () => page?.querySelector<HTMLElement>("[role=switch]"));
      onDeleted();
    });
  return (
    <>
      <Row label="Delete account">
        <Button
          small
          variant="danger"
          disabled={app.readOnly}
          disabledReason={deleteReason(account, local)}
          onClick={() => {
            asker.current = opener();
            setAsking(true);
          }}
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
                busyLabel={deleting.busy ? "Deleting..." : undefined}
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
          {deleteAccountText(account, app.machine).map((line) => (
            <p key={line}>{line}</p>
          ))}
          <Input label={`Type ${confirmDelete} to confirm`} value={typed} onInput={setTyped} />
          {deleting.error && <ErrorText as="p">{deleting.error}</ErrorText>}
        </Dialog>
      )}
    </>
  );
}
