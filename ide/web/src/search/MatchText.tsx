// One change on a line, as Replace in files and an edit's preview list them:
// the text around it, what goes and what comes.
import type { LineChange } from "./picks.ts";
import "./replace.css";

export function MatchText({ m }: { m: LineChange }) {
  return (
    <>
      <span class="replace-line muted">{m.line}</span>
      <code class="replace-text">
        {m.before}
        <del>{m.text}</del>
        <ins>{m.with}</ins>
        {m.after}
      </code>
    </>
  );
}
