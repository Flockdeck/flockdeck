// Each pane is drawn once, into an element of its own, and that element is
// moved between the places that show it. A move then keeps the pane's state:
// a terminal's scrollback, an editor's undo, a list's scroll position.

/** The element a pane is drawn into, made on first use and kept for the window's life. */
export class PaneHosts<Id extends string> {
  #hosts = new Map<Id, HTMLElement>();
  // The element that had the focus in a pane taken from its place, to give it back where the pane lands.
  #focus = new Map<Id, HTMLElement>();
  readonly #doc: Document;

  constructor(doc: Document) {
    this.#doc = doc;
  }

  of(id: Id): HTMLElement {
    let el = this.#hosts.get(id);
    if (!el) {
      el = this.#doc.createElement("div");
      el.className = "pane-host";
      this.#hosts.set(id, el);
    }
    return el;
  }

  /** Puts the pane's element in slot. Returns the undo, which leaves it alone once another slot has it. */
  attach(id: Id, slot: HTMLElement): () => void {
    const el = this.of(id);
    const active = this.#doc.activeElement as HTMLElement | null;
    const focused = this.#focus.get(id) ?? (active && el.contains(active) ? active : undefined);
    this.#focus.delete(id);
    slot.appendChild(el);
    if (focused?.isConnected && this.#doc.activeElement !== focused) focused.focus();
    return () => {
      if (el.parentNode !== slot) return;
      const now = this.#doc.activeElement as HTMLElement | null;
      if (now && el.contains(now)) this.#focus.set(id, now);
      slot.removeChild(el);
    };
  }

  /** Forgets where the focus was in a pane that closed rather than moved. */
  closed(id: Id): void {
    this.#focus.delete(id);
  }
}
