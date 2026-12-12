// The screen keyboard. iOS draws it over the page and leaves the layout
// viewport its full height, so the phone fits itself to the visual viewport,
// which is what the keyboard leaves showing. While it is up, the tab bar and
// the terminal's tools give their room to what is typed.
import type { RefObject } from "preact";
import { useEffect, useState } from "preact/hooks";

// Inputs that open no keyboard.
const keyless = new Set(["button", "checkbox", "color", "file", "image", "radio", "range", "reset", "submit"]);

/** Whether a field that opens the screen keyboard has the focus, on a touch screen. */
export function onScreenKeyboard(focused: Element | null, touch: boolean): boolean {
  if (!touch || !focused) return false;
  if (focused instanceof HTMLTextAreaElement) return !focused.readOnly;
  if (focused instanceof HTMLInputElement) return !focused.readOnly && !keyless.has(focused.type);
  return focused instanceof HTMLElement && focused.isContentEditable;
}

/** Fits el to the part of the page the keyboard leaves, and says whether it is up. */
export function useKeyboard(ref: RefObject<HTMLElement | null>): boolean {
  const [typing, setTyping] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const vv = window.visualViewport;
    const touch = window.matchMedia?.("(pointer: coarse)");
    const fit = () => {
      if (vv) {
        el.style.setProperty("--phone-height", `${vv.height}px`);
        el.style.setProperty("--phone-top", `${vv.offsetTop}px`);
      }
      const up = onScreenKeyboard(document.activeElement, !!touch?.matches);
      setTyping(up);
      return up;
    };
    // The field stays in sight as the keyboard comes up.
    const resized = () => {
      if (fit()) (document.activeElement as HTMLElement).scrollIntoView?.({ block: "nearest" });
    };
    vv?.addEventListener("resize", resized);
    vv?.addEventListener("scroll", fit);
    document.addEventListener("focusin", resized);
    document.addEventListener("focusout", fit);
    fit();
    return () => {
      vv?.removeEventListener("resize", resized);
      vv?.removeEventListener("scroll", fit);
      document.removeEventListener("focusin", resized);
      document.removeEventListener("focusout", fit);
    };
  }, []);
  return typing;
}
