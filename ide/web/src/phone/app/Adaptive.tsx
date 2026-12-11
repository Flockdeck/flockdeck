// The desktop window, or the phone companion on a narrow screen. Each loads
// its code only when it shows, so a phone does not fetch the desktop window.
import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import { useCurrent } from "../../app/store.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { reportShowing } from "../../notify/showing.ts";
import { lazy } from "../../app/lazy.tsx";
import { answerAsks, takePushTap } from "./pushTap.ts";

const PhoneShell = lazy(() => import("./PhoneShell.tsx").then((m) => m.PhoneShell));
const Shell = lazy(() => import("../../app/Shell.tsx").then((m) => m.Shell));

/** The desktop window, or the companion on a narrow screen. desk replaces the desktop window in tests. */
export function Adaptive(p: { desk?: () => ComponentChildren }) {
  const app = useApp();
  const { width } = useAppPick("width");
  useEffect(() => reportShowing(app, document), [app]);
  const [full, setFull] = useState(false);
  // The mark of a page opened by a tap leaves the address whichever client
  // is shown; only the phone acts on it.
  const [fromPush] = useState(() => !!globalThis.location && takePushTap(location, (url) => history.replaceState(null, "", url)));
  // Chosen once on a narrow screen, the desktop client stays.
  const phone = width === "phone" && !full;
  const isPhone = useCurrent(phone);
  useEffect(() => answerAsks(() => isPhone.current), []);
  return phone ? <PhoneShell onFullIde={() => setFull(true)} fromPush={fromPush} /> : p.desk ? <>{p.desk()}</> : <Shell />;
}
