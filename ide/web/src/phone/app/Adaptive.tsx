// The desktop window, or the phone companion on a narrow screen. The phone's
// code loads only when a phone shows it.
import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import { useCurrent } from "../../app/store.ts";
import { useAppPick } from "../../app/ctx.ts";
import { lazy } from "../../app/lazy.tsx";
import { answerAsks, takePushTap } from "./pushTap.ts";

const PhoneShell = lazy(() => import("./PhoneShell.tsx").then((m) => m.PhoneShell));

/** The desktop window, or the companion on a narrow screen. */
export function Adaptive(p: { desk: () => ComponentChildren }) {
  const { width } = useAppPick("width");
  const [full, setFull] = useState(false);
  // The mark of a page opened by a tap leaves the address whichever client
  // is shown; only the phone acts on it.
  const [fromPush] = useState(() => !!globalThis.location && takePushTap(location, (url) => history.replaceState(null, "", url)));
  // Chosen once on a narrow screen, the desktop client stays.
  const phone = width === "phone" && !full;
  const isPhone = useCurrent(phone);
  useEffect(() => answerAsks(() => isPhone.current), []);
  return phone ? <PhoneShell onFullIde={() => setFull(true)} fromPush={fromPush} /> : <>{p.desk()}</>;
}
