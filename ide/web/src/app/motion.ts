// The reader's motion preference. There are no transitions or animations;
// what is left is a blinking caret, which stops when less motion is asked for.

/** Whether the system asks for less motion. */
export const reducedMotion = (): boolean => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

/** CodeMirror's caret blink rate in milliseconds: 0, no blinking, when less motion is asked for. */
export const caretBlinkRate = (): number => (reducedMotion() ? 0 : 1200);
