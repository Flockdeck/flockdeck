// What the host says a start would run, and why it would refuse one, for the
// desk's New session and the phone's Start alike. The host builds the command,
// so what is shown is what runs.
import { useEffect, useState } from "preact/hooks";
import type { SessionPreview, SessionStartParams } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";

/** The preview of starting with params, read again a moment after they change and on reconnect; undefined while there is none. */
export function useStartPreview(params: SessionStartParams | undefined): SessionPreview | undefined {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const [preview, setPreview] = useState<SessionPreview>();
  const key = params && !app.readOnly ? JSON.stringify(params) : undefined;
  useEffect(() => {
    if (!key) return setPreview(undefined);
    let current = true;
    const t = setTimeout(() => {
      app.transport.call("sessions.preview", JSON.parse(key) as SessionStartParams).then(
        (r) => current && setPreview(r),
        () => current && setPreview(undefined),
      );
    }, 300);
    return () => {
      current = false;
      clearTimeout(t);
    };
  }, [key, conn.status]);
  return preview;
}
