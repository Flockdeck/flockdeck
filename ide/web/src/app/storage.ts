export interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** The list of strings kept under key, or none if it is missing or damaged. */
export function readStrings(storage: Storage, key: string): string[] {
  try {
    const v: unknown = JSON.parse(storage.getItem(key) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}
