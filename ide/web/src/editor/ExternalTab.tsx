// A file outside the project that a language server pointed to, such as a
// standard library's source, read only.
import { Banner } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp } from "../app/ctx.ts";
import { externalName, type Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { visible } from "../app/text.ts";
import { Viewer } from "./views.ts";

export function ExternalTab({ tab }: { tab: Extract<Tab, { kind: "external" }> }) {
  const app = useApp();
  const file = useLoad(() => app.transport.call("lsp.external", { path: tab.path }), [tab.path]);
  const name = externalName(tab.path);
  if (file.error) return <Banner tone="error" title={`Cannot show ${name}`}>{file.error}</Banner>;
  if (!file.value) return <Loading text="Opening..." />;
  return (
    <div class="file-tab">
      <p class="muted compare-notes">{visible(tab.path)}, outside the project, read only.</p>
      <Viewer path={tab.path.replace(/\\/g, "/")} text={file.value.text} name={name} line={tab.line} col={tab.col} />
    </div>
  );
}
