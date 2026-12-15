// A file as one commit has it, read only.
import { Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { Viewer } from "../editor/views.ts";
import { baseOf } from "../files/ops.ts";
import { readAtRef, refLabel } from "./model.ts";
import { visible } from "../app/text.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

export function FileAtTab({ tab }: { tab: Extract<Tab, { kind: "fileAt" }> }) {
  const app = useApp();
  const at = useLoad(() => readAtRef(app.transport, app.fileRef(tab), tab.ref), [tab.path, tab.checkout, tab.ref]);
  const name = `${visible(baseOf(tab.path))} at ${refLabel(tab.ref)}`;
  if (at.error) return <ReadFailed load={at} title={`Cannot show ${name}`} />;
  if (!at.value) return <Loading text="Opening..." load={at} />;
  const { side, path } = at.value;
  const renamed = path !== tab.path ? ` It was named ${path} then.` : "";
  return (
    <div class="file-tab">
      <p class="muted compare-notes">
        {visible(baseOf(tab.path))} as {refLabel(tab.ref)} has it, read only.{renamed}
      </p>
      {side.kind === "text" ? (
        <Viewer path={path} text={side.text} name={name} />
      ) : (
        <Placeholder>{side.kind === "missing" ? `${refLabel(tab.ref)} has no such file.` : "This file is not text."}</Placeholder>
      )}
    </div>
  );
}
