// The conflicts left by merging unsaved text with the file as it changed on
// disk, resolved as a git merge's are. Done gives the file back to the editor,
// unsaved, to be checked and saved; Cancel puts the unsaved text back as it
// was.
import { useApp, useAppPick } from "../app/ctx.ts";
import { visible } from "../app/text.ts";
import { Button } from "../controls/index.ts";
import { OwnerButton } from "../app/owner.tsx";
import { baseOf } from "./paths.ts";
import { hasMarkers } from "../conflict/model.ts";
import { Resolver } from "../conflict/Resolver.tsx";

export function DiskMerge(p: { bufferKey: string; path: string; text: string }) {
  const app = useApp();
  const { width } = useAppPick("width");
  return (
    <Resolver
      bufferKey={p.bufferKey}
      path={p.path}
      text={p.text}
      lead={`${visible(baseOf(p.path))} changed on disk and in your unsaved text.`}
      finish="Done takes you back to the file."
      apply={
        <OwnerButton small variant="primary" disabledReason={hasMarkers(p.text) ? "Conflict markers remain" : undefined} onClick={() => app.buffers.doneMerging(p.bufferKey)}>
          Done
        </OwnerButton>
      }
      whole={
        <Button small onClick={() => app.buffers.cancelMerge(p.bufferKey)}>
          Cancel merge
        </Button>
      }
      narrow={width === "phone"}
      sides={{ ours: "your unsaved text", theirs: "the file on disk" }}
    />
  );
}
