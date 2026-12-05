// xterm measures a character cell when a terminal opens. A web font the page
// has not used yet is still loading then, so the cell is the fallback font's
// and the grid does not fit its box once the real one is drawn.
export interface FontOptions {
  fontFamily?: string;
  fontSize?: number;
}

export async function remeasureWhenLoaded(fonts: { load(font: string): Promise<unknown> }, options: FontOptions): Promise<void> {
  const family = options.fontFamily;
  if (!family) return;
  await fonts.load(`${options.fontSize}px ${family}`);
  // xterm measures again only when the option changes.
  options.fontFamily = "monospace";
  options.fontFamily = family;
}
