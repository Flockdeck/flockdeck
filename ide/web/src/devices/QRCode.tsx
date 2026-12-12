// A QR code, from the squares the host worked out (internal/qrcode), for
// something on this computer that another device needs: the pairing link,
// the remote page's address, a join code. Black on white in either theme, so
// any camera reads it. Its text is always shown beside it.
const quiet = 4;

/** An SVG path of the dark squares, each row's runs as one rectangle, inside a four-square quiet zone. */
export function qrPath(rows: readonly string[]): string {
  let d = "";
  rows.forEach((row, y) => {
    for (const run of row.matchAll(/1+/g)) d += `M${run.index + quiet} ${y + quiet}h${run[0].length}v1h-${run[0].length}z`;
  });
  return d;
}

export function QRCode({ rows, label, large }: { rows: readonly string[]; label: string; large?: boolean }) {
  const side = rows.length + 2 * quiet;
  return (
    <svg class={large ? "qr-code qr-code-large" : "qr-code"} role="img" aria-label={label} viewBox={`0 0 ${side} ${side}`} shape-rendering="crispEdges">
      <rect width={side} height={side} fill="#fff" />
      <path d={qrPath(rows)} fill="#000" />
    </svg>
  );
}
