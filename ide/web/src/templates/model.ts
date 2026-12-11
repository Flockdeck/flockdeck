// Live templates: the editor's own, and the person's, kept on the host. A
// template is written when Tab follows its abbreviation in a file of its
// language; its tab stops are then filled in with Tab and Shift+Tab.
import type { LiveTemplate } from "../../../proto/ts/proto.ts";
import { createStore, type Store } from "../app/store.ts";
import type { Transport } from "../net/transport.ts";

/** The editor's own templates. Body: ${1:name} is a tab stop with a default, ${} where the caret ends. */
export const builtInTemplates: readonly LiveTemplate[] = [
  { abbr: "iferr", language: "go", description: "Return the error if there is one", body: "if err != nil {\n\treturn ${1:err}\n}\n${}" },
  { abbr: "forr", language: "go", description: "A for loop over a range", body: "for ${1:i}, ${2:v} := range ${3:list} {\n\t${}\n}" },
  { abbr: "test", language: "go", description: "A test function", body: "func Test${1:Name}(t *testing.T) {\n\t${}\n}" },
  { abbr: "main", language: "go", description: "The main function", body: "func main() {\n\t${}\n}" },
  { abbr: "fn", language: "typescript", description: "A function", body: "function ${1:name}(${2}) {\n\t${}\n}" },
  { abbr: "test", language: "typescript", description: "A test", body: 'test("${1:does something}", () => {\n\t${}\n});' },
];

/** A template's text as a file starts with it: each field at its default, and no stops. */
export function templateText(body: string): string {
  return body.replace(/\$\{\d*(?::([^}]*))?\}/g, (_, value: string | undefined) => value ?? "");
}

/** The template language of a file, from its name. */
export function languageOf(path: string): string | undefined {
  if (/\.go$/i.test(path)) return "go";
  if (/\.(ts|tsx|mts|cts|js|jsx|mjs|cjs)$/i.test(path)) return "typescript";
  if (/\.pyi?$/i.test(path)) return "python";
  return undefined;
}

/** The template an abbreviation writes in a file: the person's before the editor's, and one for the file's language before one for every language. */
export function templateFor(abbr: string, path: string, mine: readonly LiveTemplate[]): LiveTemplate | undefined {
  const language = languageOf(path);
  const fits = (t: LiveTemplate) => t.abbr === abbr && (!t.language || t.language === language);
  const rank = (t: LiveTemplate) => (t.language ? 0 : 1);
  return [...mine.filter(fits).sort((a, b) => rank(a) - rank(b)), ...builtInTemplates.filter(fits)][0];
}

interface TemplatesView {
  mine: LiveTemplate[];
  /** Where a damaged file of templates was moved, to be said once. */
  unreadable: string | undefined;
}

/** The person's templates, as the host keeps them. A Watch window has none. */
export class Templates {
  readonly store: Store<TemplatesView> = createStore<TemplatesView>({ mine: [], unreadable: undefined });
  #transport: Pick<Transport, "call">;

  constructor(transport: Pick<Transport, "call">) {
    this.#transport = transport;
  }

  async load(): Promise<void> {
    const r = await this.#transport.call("templates.list", {});
    this.store.set({ mine: r.templates, unreadable: r.unreadable });
  }

  /** Keeps the list on the host; a refusal is thrown, for the form to show. */
  async save(list: LiveTemplate[]): Promise<void> {
    const r = await this.#transport.call("templates.set", { templates: list });
    this.store.set({ mine: r.templates, unreadable: undefined });
  }
}
