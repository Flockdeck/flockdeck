export interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

/** A Storage that lasts as long as the page, for tests and windows with none. */
export const memoryStorage = (): Storage => {
  const m = new Map<string, string>();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v), removeItem: (k) => void m.delete(k) };
};

/** What stored text holds, or undefined when it is missing or damaged. The caller checks its shape. */
export function parseJSON(text: string | null): unknown {
  if (text === null) return undefined;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return undefined;
  }
}

/** The list of strings kept under key, or none if it is missing or damaged. */
export function readStrings(storage: Storage, key: string): string[] {
  const v = parseJSON(storage.getItem(key));
  return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
}
