// Text fields, for the context menus.

export type Field = HTMLInputElement | HTMLTextAreaElement;

const textTypes = new Set(["text", "search", "url", "tel", "email", "password", "number", ""]);

/**
 * The text field an event is in, if any. The code editor and the terminal
 * have menus of their own, and the terminal's hidden textarea is not a field.
 */
export function fieldOf(target: EventTarget | null): Field | HTMLElement | undefined {
  if (!(target instanceof Element) || target.closest(".cm-editor, .xterm")) return undefined;
  if (target instanceof HTMLTextAreaElement) return target;
  if (target instanceof HTMLInputElement) return textTypes.has(target.type) ? target : undefined;
  return target.closest<HTMLElement>("[contenteditable]:not([contenteditable=false])") ?? undefined;
}

export const isField = (el: HTMLElement): el is Field => el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement;

/** Puts text in place of the field's selection, as typing it would. Empty text deletes it. */
export function insertText(el: Field | HTMLElement, text: string): void {
  el.focus();
  // execCommand keeps the field's undo history where the browser has it.
  if (typeof document.execCommand === "function" && document.execCommand(text ? "insertText" : "delete", false, text)) return;
  if (!isField(el)) return;
  const from = el.selectionStart ?? el.value.length;
  const to = el.selectionEnd ?? from;
  el.setRangeText(text, from, to, "end");
  el.dispatchEvent(new Event("input", { bubbles: true }));
}
