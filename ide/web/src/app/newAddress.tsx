// The field for the new address a restarted host printed, on the desk's
// lost-connection dialog and the phone's screen for a token that no longer
// works. Connecting keeps the token from the address and tries again.
import { useState } from "preact/hooks";
import { Input } from "../controls/Field.tsx";
import { keepToken, tokenIn } from "../net/socket.ts";
import type { Controller } from "./controller.ts";

/** The New address field, and connect, which takes the token from it and tries again. */
export function useNewAddress(app: Pick<Controller, "transport">) {
  const [address, setAddress] = useState("");
  const [error, setError] = useState<string>();
  const connect = () => {
    const token = tokenIn(address, location.origin);
    if (!token) {
      setError(`Paste the full address, starting ${location.origin}/. If the address has changed, copy your unsaved text first.`);
      return;
    }
    setError(undefined);
    keepToken(token);
    app.transport.retryNow();
  };
  return { connect, field: <Input label="New address" value={address} onInput={setAddress} error={error} /> };
}
