// The words the TODO view looks for.

/** The words typed in the setting, split at spaces and commas. */
export const todoWords = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);
