// A browser DOM for tests that need effects, events and re-renders, which
// rendering to a string does not run. Import it before the components: it
// puts happy-dom's window on the global object. Tests that do not import it
// run without a DOM, as before.
import { after } from "node:test";
import { Window } from "happy-dom";
import { h, render, type ComponentChildren } from "preact";
import { act } from "preact/test-utils";

export const window = new Window({ url: "http://localhost/" });
// Closing the page ends its timers and observers, which would otherwise keep
// the test process alive after its last test.
after(() => window.happyDOM.close());

const names = [
  "window", "Window", "document", "navigator", "location", "history", "localStorage", "sessionStorage",
  "Node", "Element", "HTMLElement", "HTMLInputElement", "HTMLTextAreaElement", "SVGElement", "Text", "DocumentFragment",
  "Event", "CustomEvent", "KeyboardEvent", "MouseEvent", "PointerEvent", "FocusEvent", "InputEvent",
  "MutationObserver", "ResizeObserver", "customElements", "getComputedStyle", "matchMedia",
  "requestAnimationFrame", "cancelAnimationFrame",
  "history", "MessageEvent", "addEventListener", "removeEventListener", "dispatchEvent", "visualViewport", "scrollTo", "innerWidth", "innerHeight",
];
const w = window as unknown as Record<string, unknown>;
for (const name of names) {
  const value = w[name];
  Object.defineProperty(globalThis, name, {
    value: typeof value === "function" && /^[a-z]/.test(name) ? value.bind(window) : value,
    configurable: true,
    writable: true,
  });
}

/** Draws children into a new element of the page, effects run. */
export async function mount(children: ComponentChildren): Promise<{ root: HTMLElement; unmount(): Promise<void> }> {
  const root = document.createElement("div");
  document.body.appendChild(root);
  await act(() => render(h("div", null, children), root));
  return {
    root,
    async unmount() {
      await act(() => render(null, root));
      root.remove();
    },
  };
}

/** Runs f and then whatever renders and effects it caused. */
export async function settled(f: () => unknown = () => {}): Promise<void> {
  await act(async () => {
    await f();
    await new Promise((r) => setTimeout(r, 30));
  });
}

/** Waits, letting renders settle, until ok holds: for a view whose code loads lazily, say. */
export async function until(ok: () => boolean, ms = 10000): Promise<void> {
  const end = Date.now() + ms;
  while (!ok()) {
    if (Date.now() > end) throw new Error("timed out waiting");
    await settled();
  }
}

/** Whether a button is off: disabled, or aria-disabled as a Button with a reason is. */
export const isOff = (b: Element): boolean => (b as HTMLButtonElement).disabled || b.getAttribute("aria-disabled") === "true";

/** The button whose text is label, which must be there. */
export function button(root: HTMLElement, label: string): HTMLButtonElement {
  const b = [...root.querySelectorAll("button")].find((x) => x.textContent?.trim() === label);
  if (!b) throw new Error(`no button "${label}" in ${root.innerHTML.slice(0, 300)}`);
  return b as HTMLButtonElement;
}

/** The page's clipboard, for the length of one test. */
export function clipboard(t: { after(f: () => void): void }, readText: () => Promise<string>) {
  const written: string[] = [];
  const was = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { readText, writeText: async (s: string) => void written.push(s) },
  });
  t.after(() => (was ? Object.defineProperty(navigator, "clipboard", was) : delete (navigator as { clipboard?: unknown }).clipboard));
  return written;
}
