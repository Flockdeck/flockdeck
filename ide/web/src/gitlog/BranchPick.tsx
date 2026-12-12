// A pick of one of the project's branches.
import { useEffect, useRef } from "preact/hooks";
import { ErrorText, Select } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useBranchList } from "./useBranchList.ts";
import { branchOptions } from "./model.ts";

/**
 * The project's branches, with none as the first choice, named first. extra
 * choices follow, such as a commit already picked. Nothing shows until the
 * names arrive, and says so if they could not be read. With focus, the pick takes the focus once it shows.
 */
export function BranchPick(p: {
  label: string;
  value: string;
  first: string;
  extra?: { value: string; label: string }[];
  focus?: boolean;
  onPick: (ref: string) => void;
}) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const branches = useBranchList(app, projectId);
  const box = useRef<HTMLDivElement>(null);
  const shown = !!branches.value;
  useEffect(() => {
    if (shown && p.focus) box.current?.querySelector("select")?.focus();
  }, [shown, p.focus]);
  if (branches.error) return <ErrorText>The branches could not be read: {branches.error}</ErrorText>;
  if (!branches.value) return null;
  return (
    <div class="gitlog-branch" ref={box}>
      <Select label={p.label} value={p.value} options={[...branchOptions(branches.value, p.first), ...(p.extra ?? [])]} onInput={p.onPick} />
    </div>
  );
}
