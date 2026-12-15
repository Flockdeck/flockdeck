// The kinds of scratch file New scratch file offers, and the name a new one
// takes. Apart from model.ts, which the entry needs for isScratch.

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
