// Scratch files: a project's notes and snippets, which the host keeps in its
// own data folder rather than in a checkout. Tabs and requests name them by
// the checkout ScratchCheckout, so the editor, its language servers and the
// files methods treat them as any file; git and the rest leave them out.
import { ScratchCheckout } from "../../../proto/ts/proto.ts";

export { ScratchCheckout };

/** Whether a checkout is the project's scratch files. */
export const isScratch = (checkout: string) => checkout === ScratchCheckout;

/** A kind of scratch file: what it is called and the extension that gives the editor its language. */
export interface ScratchLanguage {
  id: string;
  label: string;
  ext: string;
}

export const scratchLanguages: readonly ScratchLanguage[] = [
  { id: "text", label: "Plain text", ext: "txt" },
  { id: "markdown", label: "Markdown", ext: "md" },
  { id: "go", label: "Go", ext: "go" },
  { id: "typescript", label: "TypeScript", ext: "ts" },
  { id: "javascript", label: "JavaScript", ext: "js" },
  { id: "python", label: "Python", ext: "py" },
  { id: "json", label: "JSON", ext: "json" },
  { id: "html", label: "HTML", ext: "html" },
  { id: "css", label: "CSS", ext: "css" },
];

/**
 * The file name a new scratch file takes: the name given, or "scratch", with
 * the language's extension, and a number after it when that is taken.
 */
export function scratchName(name: string, lang: ScratchLanguage, taken: readonly string[]): string {
  const suffix = "." + lang.ext;
  let base = name.trim() || "scratch";
  if (base.toLowerCase().endsWith(suffix)) base = base.slice(0, -suffix.length) || "scratch";
  const used = new Set(taken.map((t) => t.toLowerCase()));
  for (let n = 1; ; n++) {
    const file = (n === 1 ? base : `${base} ${n}`) + suffix;
    if (!used.has(file.toLowerCase())) return file;
  }
}
