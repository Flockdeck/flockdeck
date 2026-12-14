// The provider a project's new sessions run on unless a session or its role
// names another.
import type { Project, Provider } from "../../../proto/ts/proto.ts";
import { Select } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas } from "../app/hostcaps.ts";
import { providerOptions } from "./model.ts";

/**
 * Nothing from a host older than providers. providers is the caller's list,
 * so one added beside it is offered at once; save runs the call with the
 * caller's busy state and error; addHint says where providers are added in
 * this layout.
 */
export function ProjectProviderSelect(p: { project: Project; providers: readonly Provider[]; save: (call: () => Promise<unknown>) => void; addHint: string }) {
  const app = useApp();
  const { providers } = p;
  if (!hostHas(app, "providers")) return null;
  const { project } = p;
  return (
    <Select
      label="Provider for new sessions"
      hint={providers.length > 1 ? "A session or its role can name another." : p.addHint}
      value={project.provider || ""}
      options={providerOptions(providers.slice(1), "Anthropic")}
      onInput={(provider) => p.save(async () => app.replaceProject(await app.transport.call("settings.setProvider", { projectId: project.id, provider })))}
      disabled={app.readOnly}
    />
  );
}
