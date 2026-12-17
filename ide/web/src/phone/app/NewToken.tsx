// What the phone shows once the host refuses the page's token: a field for
// the new address.
import { useApp } from "../../app/ctx.ts";
import { Button } from "../../controls/Button.tsx";
import { useNewAddress } from "../../app/newAddress.tsx";

/** A token the host no longer takes: paste the address it printed since, as on the desk. */
export function NewToken() {
  const app = useApp();
  const { connect, field } = useNewAddress(app);
  return (
    <form class="phone-page" onSubmit={(e) => (e.preventDefault(), connect())}>
      <h2>This page's access token no longer works</h2>
      <p>Paste the new address Flockdeck printed on the machine, or run flockdeck there with no command.</p>
      {field}
      <Button variant="primary" submit>
        Connect
      </Button>
    </form>
  );
}
