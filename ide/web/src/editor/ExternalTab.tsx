// A file outside the project that a language server pointed to, such as a
// standard library's source, read only.
import { Banner } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { whyHostCannot } from "../app/hostcaps.ts";
import { externalName, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { visible } from "../app/text.ts";
import { Viewer } from "./views.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

type External = Extract<Tab, { kind: "external" }>;

export function ExternalTab({ tab }: { tab: External }) {
  const app = useApp();
  useAppPick("conn");
  const cannot = whyHostCannot(app, "externalFiles");
  if (cannot) return <Banner tone="info" title={`Cannot show ${externalName(tab.path)}`}>{cannot}</Banner>;
  return <ExternalFile tab={tab} />;
}

function ExternalFile({ tab }: { tab: External }) {
  const app = useApp();
  const file = useLoad(() => app.transport.call("lsp.external", { path: tab.path }), [tab.path]);
  const name = externalName(tab.path);
  if (file.error) return <ReadFailed load={file} title={`Cannot show ${name}`} />;
  if (!file.value) return <Loading text="Opening..." load={file} />;
  return (
    <div class="file-tab">
      <p class="muted compare-notes">{visible(tab.path)}, outside the project, read only.</p>
      <Viewer path={tab.path.replace(/\\/g, "/")} text={file.value.text} name={name} line={tab.line} col={tab.col} />
    </div>
  );
}
