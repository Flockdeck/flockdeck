// What every menu of a file offers, the same in its tab, the file tree, the
// editor and a row of Changes: where it is, its path, its history and the
// comparisons. Each menu adds its own items around these.
import { copyItem, type MenuItem } from "../app/bits.tsx";
import type { Controller } from "../app/controller.ts";
import { isMac } from "../app/ctx.ts";
import { compareWithClipboard } from "../compare/model.ts";
import { fileHistoryItems, lineHistoryItem } from "../gitlog/model.ts";
import { bindingOf, changedOn, comboLabel } from "../settings/model.ts";
import { isScratch } from "../scratch/model.ts";
import { reference } from "./ops.ts";

export interface FileMenuOptions {
  /** Leaves out Select in Files, for the file tree's own rows. */
  inFiles?: boolean;
  /** The lines picked in the editor, for Copy reference and their history. */
  lines?: { start: number; end: number; unsaved: boolean };
  /** A file git does not track has no git history. */
  untracked?: boolean;
}

export function fileItems(app: Controller, checkout: string, path: string, o: FileMenuOptions = {}): MenuItem[] {
  const open = (t: Parameters<Controller["open"]>[0]) => app.open(t);
  const say = (t: string) => app.say(t);
  const history = fileHistoryItems(open, checkout, path, true).filter((m) => !(o.untracked && m.label === "Show git history"));
  return [
    ...(o.inFiles
      ? []
      : [{ label: "Select in Files", hint: comboLabel(bindingOf("selectInFiles", changedOn(app.state.settings)), isMac()), separated: true, run: () => app.selectInFiles({ path, checkout }) }]),
    { ...copyItem("Copy path", path, say), separated: !!o.inFiles },
    ...(o.lines ? [{ ...copyItem("Copy reference", reference(path, o.lines.start, o.lines.end), say), separated: false }] : []),
    ...history,
    ...(o.lines && !isScratch(checkout) ? [lineHistoryItem(open, checkout, path, o.lines.start, o.lines.end, o.lines.unsaved)] : []),
    { label: "Compare with clipboard", run: () => void app.attempt(() => compareWithClipboard(open, checkout, path)) },
  ];
}
