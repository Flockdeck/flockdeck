// Find in the terminal, as the desktop's command box does it, with buttons for
// a phone that has no Shift+Enter.
import { useEffect, useRef, useState } from "preact/hooks";
import { Button } from "../../controls/index.ts";
import { matchText, type Held } from "../../term/held.ts";
import { useApp } from "../../app/ctx.ts";
import type { Session } from "../../../../proto/ts/proto.ts";
import { SearchWhole } from "../../term/SearchWhole.tsx";

/** onClose: Escape in the field, which closes Find as pressing Find again does. */
/** session: the session the terminal is of, whose whole conversation can be searched with open. */
export function Find(p: { t: Pick<Held, "find" | "onMatches">; onClose: () => void; session?: Session; open?: (find: string) => void }) {
  const app = useApp();
  const [query, setQuery] = useState("");
  const [count, setCount] = useState<[number, number]>();
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => p.t.onMatches((i, n) => setCount([i, n])), [p.t]);
  useEffect(() => field.current?.focus(), []);
  // Back first, as on the desktop: the newest output is at the bottom.
  const find = (back: boolean) => query && p.t.find(query, back);
  return (
    <div class="phone-find" role="search">
      <input
        ref={field}
        type="search"
        class="input"
        aria-label="Find in terminal"
        placeholder="Find in terminal"
        enterkeyhint="search"
        autocapitalize="off"
        autocomplete="off"
        spellcheck={false}
        value={query}
        onInput={(e) => {
          setQuery(e.currentTarget.value);
          p.t.find(e.currentTarget.value, true);
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") return (e.preventDefault(), p.onClose());
          if (e.key !== "Enter") return;
          e.preventDefault();
          find(!e.shiftKey);
        }}
      />
      <span class="muted" aria-live="polite">
        {matchText(query, count, app.state.settings.terminal.scrollback)}
      </span>
      <Button disabled={!query} onClick={() => find(true)}>
        Previous
      </Button>
      <Button disabled={!query} onClick={() => find(false)}>
        Next
      </Button>
      {p.open && <SearchWhole query={query} count={count} session={p.session} open={p.open} />}
    </div>
  );
}
