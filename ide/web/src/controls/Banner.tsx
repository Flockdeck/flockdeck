// In a file of its own: the phone's first load shows banners, and none of the
// other surfaces.
import type { ComponentChildren } from "preact";

/**
 * quiet: not a live region, for one whose words change as it is used and are
 * said another way. actions: its buttons, kept out of the live region with
 * the title and words, so that a label that changes, or output shown, is not
 * read out again with them.
 */
export function Banner(p: { tone: "info" | "warning" | "error"; title: string; quiet?: boolean; actions?: ComponentChildren; children?: ComponentChildren }) {
  const role = p.quiet ? undefined : p.tone === "error" ? "alert" : "status";
  const said = (
    <>
      <span class="banner-title">{p.title}</span>
      {p.children}
    </>
  );
  return (
    <div class={"banner banner-" + p.tone} role={p.actions === undefined ? role : undefined}>
      {p.actions === undefined ? (
        said
      ) : (
        <>
          <div class="banner-said" role={role}>
            {said}
          </div>
          {p.actions}
        </>
      )}
    </div>
  );
}
