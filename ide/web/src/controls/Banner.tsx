// In a file of its own: the phone's first load shows banners, and none of the
// other surfaces.
import type { ComponentChildren } from "preact";

export function Banner(p: { tone: "info" | "warning" | "error"; title: string; children?: ComponentChildren }) {
  return (
    <div class={"banner banner-" + p.tone} role={p.tone === "error" ? "alert" : "status"}>
      <span class="banner-title">{p.title}</span>
      {p.children}
    </div>
  );
}
