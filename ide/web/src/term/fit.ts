// How a window that did not size a terminal shows the size another window
// chose: the same columns, in a smaller font if they do not fit, down to a
// size that can still be read, and past that by scrolling sideways.

/** The smallest text a fitted terminal is shrunk to, in px. */
export const minFontSize = 10;

/**
 * The font size that shows cols columns where fitted columns fit at base.
 * It never grows past base, and keeps to half pixels so the text stays sharp.
 */
export function fitFont(base: number, fitted: number, cols: number): number {
  if (fitted >= cols) return base;
  return Math.max(Math.min(minFontSize, base), Math.floor(((base * fitted) / cols) * 2) / 2);
}

/** Said under a terminal another window sizes. */
export const sizedElsewhereText = (canType: boolean) =>
  canType ? "Sized by another window. Type here to fit it to this one." : "Sized by another window.";
