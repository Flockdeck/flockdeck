// Beside a find in a session's terminal that found nothing: the terminal keeps
// only its last lines, and the session's whole conversation can be searched.
import type { Session } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { Button } from "../controls/index.ts";

/** count: what the find in the terminal found. open: reads the session's conversation on the first message that says find. */
export function SearchWhole(p: { query: string; count: [number, number] | undefined; session: Session | undefined; open: (find: string) => void; small?: boolean }) {
  const app = useApp();
  const find = p.query.trim();
  // A Watch device cannot read a conversation, and a search is of 2 characters or more.
  if (!p.session || app.watchOnly || p.count?.[1] !== 0 || find.length < 2) return null;
  return (
    <Button small={p.small} variant="link" onClick={() => p.open(find)}>
      Search the whole conversation
    </Button>
  );
}
