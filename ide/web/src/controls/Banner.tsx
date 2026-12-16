// In a file of its own: the phone's first load shows banners, and none of the
// other surfaces.
import type { ComponentChildren } from "preact";

/** quiet: not a live region, for one whose words change as it is used and are said another way. */
export function Banner(p: { tone: "info" | "warning" | "error"; title: string; quiet?: boolean; children?: ComponentChildren }) {
  return (
    <div class={"banner banner-" + p.tone} role={p.quiet ? undefined : p.tone === "error" ? "alert" : "status"}>
      <span class="banner-title">{p.title}</span>
      {p.children}
    </div>
  );
}
