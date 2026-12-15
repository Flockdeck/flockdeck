// What a new file can start from: a Go file, a Go test file, a TypeScript
// module, or one of the person's live templates.
import type { LiveTemplate } from "../../../proto/ts/proto.ts";
import { templateText } from "../templates/model.ts";
import { baseOf } from "./paths.ts";

export interface Starter {
  id: string;
  label: string;
  /** Put on the end of a name that does not end with it already. */
  ending: string;
  /** The file's text, for a file named name in a Go package pkg. */
  text(name: string, pkg: string): string;
}

/** A Go package name for the folder dir: its name in letters, digits and _, or main. */
export function goPackage(dir: string): string {
  // not shown: a name to derive an identifier from
  const name = baseOf(dir).toLowerCase().replace(/[^a-z0-9_]/g, "");
  return /^[a-z_]/.test(name) ? name : "main";
}

/** name with the starter's ending, which a Go test file puts in place of .go. */
export function fileName(name: string, s: Starter): string {
  if (!s.ending || name.endsWith(s.ending)) return name;
  if (s.ending === "_test.go" && name.endsWith(".go")) return name.slice(0, -3) + s.ending;
  return name + s.ending;
}

const testName = (file: string) => {
  const stem = file.replace(/(_test)?\.go$/, "").replace(/[^A-Za-z0-9_]/g, "_");
  return "Test" + stem.charAt(0).toUpperCase() + stem.slice(1);
};

const endings: Record<string, string> = { go: ".go", typescript: ".ts", python: ".py" };

/** The starters for a new file: the editor's three, then the person's templates. */
export function starters(mine: readonly LiveTemplate[]): Starter[] {
  return [
    { id: "go", label: "Go file", ending: ".go", text: (_, pkg) => `package ${pkg}\n` },
    {
      id: "goTest",
      label: "Go test file",
      ending: "_test.go",
      text: (name, pkg) => `package ${pkg}\n\nimport "testing"\n\nfunc ${testName(name)}(t *testing.T) {\n}\n`,
    },
    { id: "ts", label: "TypeScript module", ending: ".ts", text: () => "export {};\n" },
    ...mine.map((t, i) => ({
      id: `mine${i}`,
      label: `Live template ${t.abbr}${t.description ? `: ${t.description}` : ""}`,
      ending: endings[t.language ?? ""] ?? "",
      text: (_: string, pkg: string) => {
        const body = templateText(t.body);
        return t.language === "go" && !/^\s*package\s/m.test(body) ? `package ${pkg}\n\n${body}` : body;
      },
    })),
  ];
}
