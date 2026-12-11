// Things at lines of files, such as bookmarks and TODO items, by file.

/** The items by file, files in path order and each file's items by line. */
export function byFile<T extends { path: string; line: number; checkout?: string }>(items: readonly T[]): { checkout: string; path: string; items: T[] }[] {
  const files = new Map<string, { checkout: string; path: string; items: T[] }>();
  for (const i of items) {
    const checkout = i.checkout ?? "";
    // not shown: an id
    const k = `${checkout}\n${i.path}`;
    const f = files.get(k) ?? files.set(k, { checkout, path: i.path, items: [] }).get(k)!;
    f.items.push(i);
  }
  const list = [...files.values()].sort((a, b) => a.checkout.localeCompare(b.checkout) || a.path.localeCompare(b.path));
  for (const f of list) f.items.sort((a, b) => a.line - b.line);
  return list;
}
