import "./devices.css";

/** The 40-digit safety code of ide/docs/channel.md section 5.3: two rows of four, or four of two on a phone. */
export function SafetyCode({ code }: { code: readonly string[] }) {
  return (
    <div class="safety-code" aria-label="Safety code">
      {code.map((group, i) => (
        <span key={i}>{group}</span>
      ))}
    </div>
  );
}
