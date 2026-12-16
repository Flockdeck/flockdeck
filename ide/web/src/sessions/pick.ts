// Picking several sessions in the desk's list, as a file list picks files:
// Ctrl+click or Space adds or takes one away, Shift+click or Shift+arrow
// picks the run from the last one picked.

/** The sessions picked, in list order, and the one a run is reckoned from. */
export interface Picked {
  ids: readonly string[];
  anchor?: string;
}

export const nonePicked: Picked = { ids: [] };

/**
 * What is picked after picking id, with order the rows as listed. One alone
 * turns id over; a run picks every row from the anchor to id, kept with what
 * was picked before when add is set as well (Ctrl+Shift). With no anchor, a
 * run starts from from, the row Shift+arrow left, else at id.
 */
export function pick(order: readonly string[], was: Picked, id: string, how: { run?: boolean; add?: boolean; from?: string }): Picked {
  const from = was.anchor !== undefined && order.includes(was.anchor) ? was.anchor : (how.from ?? id);
  if (how.run) {
    const [a, b] = [order.indexOf(from), order.indexOf(id)].sort((x, y) => x - y);
    const run = new Set(order.slice(a, b! + 1));
    const keep = how.add ? new Set(was.ids) : new Set<string>();
    return { ids: order.filter((x) => run.has(x) || keep.has(x)), anchor: from };
  }
  const on = !was.ids.includes(id);
  return { ids: order.filter((x) => (x === id ? on : was.ids.includes(x))), anchor: id };
}


/** pick, with the order the session rows under list have now. */
export const pickIn = (list: Element, was: Picked, id: string, how: Parameters<typeof pick>[3]): Picked =>
  pick([...list.querySelectorAll<HTMLElement>(".session-row")].map((e) => e.dataset.key!), was, id, how);
