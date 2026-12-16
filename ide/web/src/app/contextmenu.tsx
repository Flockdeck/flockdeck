// Flockdeck's own context menus. The browser's menu never shows over the app:
// a surface with items of its own opens its menu (useMenu), and everywhere
// else this layer opens a menu that fits what was clicked or long-pressed, or
// none. The one exception is a long press on text that is not selected: the
// browser selects the word under the finger and shows its handles, and a
// second long press on the selection opens this menu. Safari on an iPhone or
// iPad sends no contextmenu for a long press, so one held still is made into
// one here, unless the browser sends its own first.
import { steady } from "./steady.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import { copyOrSay, menuPlace, pasteOrSay, useMenu, type MenuItem } from "./bits.tsx";
import { fieldOf, insertText, isField, type Field } from "./fields.ts";
import { Status } from "../controls/index.ts";

/** Whether a key opens the menu for the focused item. */
const opensMenu = (e: KeyboardEvent) =>
  (e.key === "ContextMenu" && !e.ctrlKey && !e.altKey && !e.metaKey) || (e.key === "F10" && e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey);

const selected = (el: Field | HTMLElement) =>
  isField(el) ? el.value.slice(el.selectionStart ?? 0, el.selectionEnd ?? 0) : (document.getSelection()?.toString() ?? "");

/** Cut, copy, paste and select all for a text field. */
function fieldItems(el: Field | HTMLElement, say: (text: string) => void): MenuItem[] {
  const locked = isField(el) ? el.readOnly || el.disabled : !el.isContentEditable;
  const secret = el instanceof HTMLInputElement && el.type === "password";
  const text = selected(el);
  return [
    { label: "Cut", disabled: locked || secret || !text, run: () => void copyOrSay(text, say).then((ok) => ok && insertText(el, "")) },
    { label: "Copy", disabled: secret || !text, run: () => void copyOrSay(text, say) },
    { label: "Paste", disabled: locked, run: () => pasteOrSay((t) => insertText(el, t), say) },
    {
      label: "Select all",
      separated: true,
      run: () => {
        el.focus();
        if (isField(el)) el.select();
        else document.getSelection()?.selectAllChildren(el);
      },
    },
  ];
}

/** The selected text, when target is part of the selection. */
function selectionAt(target: EventTarget | null): string {
  const s = document.getSelection();
  if (!s || s.isCollapsed || s.rangeCount === 0 || !(target instanceof Node)) return "";
  return s.getRangeAt(0).intersectsNode(target) ? s.toString() : "";
}

/**
 * The menu for a place with no menu of its own: a field, a link or selected
 * text. A touch offers to copy only the selection it pressed on.
 */
function fallbackItems(target: EventTarget | null, say: (text: string) => void, touch: boolean): MenuItem[] {
  const field = fieldOf(target);
  if (field) return fieldItems(field, say);
  const items: MenuItem[] = [];
  const text = touch ? selectionAt(target) : (document.getSelection()?.toString() ?? "");
  if (text) items.push({ label: "Copy", run: () => void copyOrSay(text, say) });
  const link = target instanceof Element ? target.closest<HTMLAnchorElement>("a[href]") : null;
  if (link) {
    items.push(
      { label: "Open link", separated: items.length > 0, run: () => void open(link.href, "_blank", "noopener") },
      { label: "Copy link address", run: () => void copyOrSay(link.href, say) },
    );
  }
  return items;
}

/** Whether a long press here is the browser's, to select the word under the finger with its handles. */
const selectsWord = (target: EventTarget | null) =>
  !fieldOf(target) &&
  !selectionAt(target) &&
  target instanceof Element &&
  !target.closest("button, a, [role=tab], [role=menuitem], [role=option], [role=treeitem], [role=button], .row");

/**
 * Takes over right click, the ContextMenu key and Shift+F10 for the whole
 * page. say shows a short message; without it the layer shows its own.
 */
/** How long a finger is held still for a menu, and how far it may drift. */
export const holdMs = 600;
const holdDrift = 10;

export function ContextMenus(p: { say?: (text: string) => void }) {
  const menu = useMenu();
  const show = useRef(menu.show);
  show.current = menu.show;
  const [note, setNote] = useState<string>();
  const latest = useRef(p.say);
  latest.current = p.say;
  useEffect(() => {
    let keyed = 0;
    let touched = 0;
    // A long press the page made into a menu, and the one being held.
    let held = 0;
    // The click of the finger that opened it, whenever it is lifted.
    let liftPending = false;
    let hold: { timer: ReturnType<typeof setTimeout>; x: number; y: number } | undefined;
    const letGo = () => {
      if (hold) clearTimeout(hold.timer);
      hold = undefined;
    };
    const say = (text: string) => (latest.current ? latest.current(text) : setNote(text));
    const onKey = (e: KeyboardEvent) => {
      if (!opensMenu(e)) return;
      const el = document.activeElement ?? document.body;
      // Terminal programs use the F-keys; the ContextMenu key opens a terminal's menu.
      if (e.key === "F10" && el.closest(".xterm")) return;
      e.preventDefault();
      e.stopPropagation();
      keyed = steady();
      // Inside a menu the key does nothing.
      if (el.closest("[role=menu]")) return;
      el.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, composed: true }));
    };
    const onPointer = (e: PointerEvent) => {
      if (e.pointerType !== "touch") return;
      touched = steady();
      liftPending = false;
      letGo();
      const target = e.target;
      const at = { clientX: e.clientX, clientY: e.clientY };
      hold = {
        x: e.clientX,
        y: e.clientY,
        timer: setTimeout(() => {
          hold = undefined;
          held = steady();
          liftPending = true;
          if (target instanceof Element && target.isConnected) target.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, composed: true, ...at }));
        }, holdMs),
      };
    };
    const onMove = (e: PointerEvent) => {
      if (hold && Math.hypot(e.clientX - hold.x, e.clientY - hold.y) > holdDrift) letGo();
    };
    // The lift after a long press that opened a menu is not also a tap.
    const onClick = (e: MouseEvent) => {
      if (liftPending) {
        liftPending = false;
        e.preventDefault();
        e.stopPropagation();
      }
    };
    const onFirst = (e: MouseEvent) => {
      // A menu is opening: a finger still held makes no second one.
      letGo();
      if (!e.isTrusted) return;
      // The browser's own long press after the page made one.
      if (steady() - held < 1000) {
        e.preventDefault();
        e.stopImmediatePropagation();
        return;
      }
      // The browser's own event for a key already handled above.
      if (steady() - keyed < 1000 && e.button !== 2) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
    };
    const onLast = (e: MouseEvent) => {
      const touch = (e as PointerEvent).pointerType === "touch" || steady() - touched < 1500;
      if (touch && selectsWord(e.target)) return;
      if (e.defaultPrevented) return;
      e.preventDefault();
      const items = fallbackItems(e.target, say, touch);
      if (items.length > 0) show.current(menuPlace(e, e.target instanceof Element ? e.target : undefined), items);
    };
    addEventListener("keydown", onKey, true);
    addEventListener("pointerdown", onPointer, true);
    addEventListener("pointermove", onMove, true);
    addEventListener("pointerup", letGo, true);
    addEventListener("pointercancel", letGo, true);
    addEventListener("click", onClick, true);
    addEventListener("contextmenu", onFirst, true);
    addEventListener("contextmenu", onLast);
    return () => {
      removeEventListener("keydown", onKey, true);
      removeEventListener("pointerdown", onPointer, true);
      removeEventListener("pointermove", onMove, true);
      removeEventListener("pointerup", letGo, true);
      removeEventListener("pointercancel", letGo, true);
      removeEventListener("click", onClick, true);
      letGo();
      removeEventListener("contextmenu", onFirst, true);
      removeEventListener("contextmenu", onLast);
    };
  }, []);
  useEffect(() => {
    if (!note) return;
    const t = setTimeout(() => setNote(undefined), 4000);
    return () => clearTimeout(t);
  }, [note]);
  return (
    <>
      {menu.node}
      <Status as="div" class="menu-note" text={note} />
    </>
  );
}
