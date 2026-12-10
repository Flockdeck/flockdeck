// What a dialog or menu gives the focus back to when it closes. Safari does
// not focus a button that is clicked, so the element that had the focus when
// it opened can be the page itself; the element last pressed stands in.
let pressed: HTMLElement | undefined;

if (typeof document !== "undefined") {
  document.addEventListener(
    "pointerdown",
    (e) => {
      const at = (e.target as Element | null)?.closest?.<HTMLElement>('button, a[href], input, select, textarea, [tabindex]');
      pressed = at && !(at as HTMLButtonElement).disabled ? at : undefined;
    },
    true,
  );
}

/** The element to give the focus back to, read as a dialog or menu opens. */
export function opener(): HTMLElement | undefined {
  const at = document.activeElement as HTMLElement | null;
  if (at && at !== document.body) return at;
  return pressed?.isConnected ? pressed : undefined;
}
