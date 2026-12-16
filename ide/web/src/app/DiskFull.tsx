// The disk holding the host's state refuses writes, full or read-only: the
// host goes on, and says which disk and what it could not save, until the
// disk takes writes again.
import { useAppPick } from "./ctx.ts";
import { lazy } from "./lazy.tsx";

const Shown = lazy(() => import("./DiskFullBanner.tsx").then((m) => m.DiskFullBanner), "");

export function DiskFull() {
  const { diskFull } = useAppPick("diskFull");
  return diskFull ? <Shown said={diskFull} /> : null;
}
