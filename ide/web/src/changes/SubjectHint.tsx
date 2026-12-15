// What a commit box says of a long first line, on the desk and the phone.

/** Where git log, a pull request's title and most tools cut a commit's first line. */
export const subjectFits = 72;

/** What is said of message's first line, when it runs past what tools show of it. */
export function subjectHint(message: string): string | undefined {
  const first = [...(message.split("\n", 1)[0] ?? "").trimEnd()].length;
  return first > subjectFits ? `The first line is ${first} characters. Git log and most tools show about ${subjectFits}; the rest can go below a blank line.` : undefined;
}

/** The hint under a commit box, said as it appears. */
export function SubjectHint(p: { message: string }) {
  const hint = subjectHint(p.message);
  return (
    <span class={hint ? "muted" : "sr"} aria-live="polite">
      {hint}
    </span>
  );
}
