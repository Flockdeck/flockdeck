export interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** A Storage that lasts as long as the page, for tests and windows with none. */
export const memoryStorage = (): Storage => {
  const m = new Map<string, string>();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v) };
};

/** The list of strings kept under key, or none if it is missing or damaged. */
export function readStrings(storage: Storage, key: string): string[] {
  try {
    const v: unknown = JSON.parse(storage.getItem(key) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}
