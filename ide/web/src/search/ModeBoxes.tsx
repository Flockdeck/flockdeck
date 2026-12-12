// Match case, Whole word and Regex, the same in Find in files and in Replace in files.
import { Checkbox } from "../controls/index.ts";
import type { SearchModes } from "./mask.ts";

export function ModeBoxes({ modes, onModes }: { modes: SearchModes; onModes: (patch: Partial<SearchModes>) => void }) {
  return (
    <>
      <Checkbox label="Match case" checked={modes.caseSensitive} onChange={(on) => onModes({ caseSensitive: on })} />
      <Checkbox label="Whole word" checked={modes.wholeWord} onChange={(on) => onModes({ wholeWord: on })} />
      <Checkbox label="Regex" checked={modes.regex} onChange={(on) => onModes({ regex: on })} />
    </>
  );
}
