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
  const { width, fullIde } = useAppPick("width", "fullIde");
  useEffect(() => reportShowing(app, document), [app]);
  // The mark of a page opened by a tap leaves the address whichever client
  // is shown, and either acts on it.
  const [fromPush] = useState(() => !!globalThis.location && takePushTap(location, (url) => history.replaceState(history.state, "", url)));
  // Chosen on a phone, the desktop window stays until Phone layout in its status bar.
  const phone = width === "phone" && !fullIde;
  const isPhone = useCurrent(phone);
  useEffect(() => answerAsks(() => isPhone.current), []);
  return phone ? <PhoneShell fromPush={fromPush} /> : p.desk ? <>{p.desk()}</> : <Shell fromPush={fromPush} />;
}
