// One change on a line, as Replace in files and an edit's preview list them:
// the text around it, what goes and what comes.
import type { LineChange } from "./picks.ts";
import "./replace.css";

/** With onOpen, the line number opens the file there; label names the file for a screen reader. */
export function MatchText({ m, onOpen, label }: { m: LineChange; onOpen?: () => void; label?: string }) {
  return (
    <>
      {onOpen ? (
        <button type="button" class="replace-line" aria-label={label ? `Open ${label} at line ${m.line}` : `Open at line ${m.line}`} title="Open the file at this line" onClick={onOpen}>
          {m.line}
        </button>
      ) : (
        <span class="replace-line muted">{m.line}</span>
      )}
      <code class="replace-text">
        {m.before}
        <del>{m.text}</del>
        <ins>{m.with}</ins>
        {m.after}
      </code>
    </>
  );
}
