// Reading the web client's own files, such as its stylesheets, in tests. The tests run compiled from
// .test-out, with ide/web as the working directory.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

export const readWebFile = (path: string) => readFileSync(join(process.cwd(), ...path.split("/")), "utf8");

/** The paths, with "/" between folders, of the files under dir whose names end in ext. */
export const webFiles = (dir: string, ext: string): string[] =>
  (readdirSync(join(process.cwd(), ...dir.split("/")), { recursive: true }) as string[]).filter((f) => f.endsWith(ext)).map((f) => `${dir}/${f.replaceAll("\\", "/")}`);

/** The declarations of the rule in the file at path whose selector list has selector, or "" when none has. */
export function ruleOf(path: string, selector: string): string {
  const css = readWebFile(path).replace(/\/\*[\s\S]*?\*\//g, "");
  return [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].find((m) => m[1]!.split(",").some((s) => s.trim() === selector))?.[2] ?? "";
}
