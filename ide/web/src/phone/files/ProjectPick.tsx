// Review and Files show one project; this says which, when there is a choice.
import { useApp, useAppPick } from "../../app/ctx.ts";
import { Select } from "../../controls/index.ts";
import { projectLabel } from "../../app/text.ts";

export function ProjectPick() {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId");
  if (projects.length < 2) return null;
  return (
    <Select
      label="Project"
      value={projectId ?? ""}
      options={projects.map((x) => ({ value: x.id, label: projectLabel(x, projects) }))}
      onInput={(id) => app.switchProject(id)}
    />
  );
}
