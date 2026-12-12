// The files a session edited, newest first, each a step from its diff.
import type { Session } from "../../../proto/ts/proto.ts";
import { Button } from "../controls/index.ts";
import { plural, visible } from "../app/text.ts";
import { editedFiles } from "./model.ts";
import "../review/review.css";

export function EditedFiles(p: { session: Session; level: 2 | 3; show?: (path: string) => void }) {
  const H = p.level === 2 ? "h2" : "h3";
  const { inside, outside } = editedFiles(p.session);
  if (inside.length + outside === 0) return null;
  return (
    <section class="edited-files" aria-label="Files it edited">
      <H>Files it edited</H>
      <ul class="edited-files-list">
        {inside.map((f) => (
          <li key={f}>
            <span class="ellipsis">{visible(f)}</span>
            {p.show && (
              <Button small variant="link" onClick={() => p.show!(f)}>
                Show diff
              </Button>
            )}
          </li>
        ))}
      </ul>
      {outside > 0 && <p class="muted">and {plural(outside, "file")} outside its folder</p>}
    </section>
  );
}
