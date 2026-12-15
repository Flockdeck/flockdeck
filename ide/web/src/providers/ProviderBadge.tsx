// The mark on a session that runs on a provider other than Anthropic. Its
// name, and the list it is read from, load only for such a session.
import { lazy } from "../app/lazy.tsx";
import { isAnthropic } from "./model.ts";

const Named = lazy(() => import("./ProviderName.tsx").then((m) => m.ProviderName), "");

/** Nothing for a session on Anthropic. */
export function ProviderBadge(p: { id: string | undefined }) {
  if (isAnthropic(p.id)) return null;
  return <Named id={p.id} />;
}
