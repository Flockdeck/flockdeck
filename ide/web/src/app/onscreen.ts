// Whether an element is in the viewport, for views that need not read while
// scrolled away.
import { useEffect, useState } from "preact/hooks";
import type { RefObject } from "preact";

/** Whether ref's element can be seen. Until known, and where it cannot be known, it can. */
export function useOnScreen(ref: RefObject<Element | null>): boolean {
  const [shown, setShown] = useState(true);
  // The element is there only after a render puts it in.
  const [el, setEl] = useState<Element | null>(null);
  useEffect(() => {
    if (ref.current !== el) setEl(ref.current);
  });
  useEffect(() => {
    setShown(true);
    if (!el || typeof IntersectionObserver === "undefined") return;
    const seen = new IntersectionObserver((entries) => setShown(entries.some((e) => e.isIntersecting)));
    seen.observe(el);
    return () => seen.disconnect();
  }, [el]);
  return shown;
}
