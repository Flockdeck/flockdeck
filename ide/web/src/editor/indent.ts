// gofmt and make indent with tabs, so a file of theirs with no indent yet
// starts with one.
const tabbed = /(\.go|\.mk|(^|\/)(GNUmakefile|[Mm]akefile))$/;

/**
 * The indent the file already uses: a tab, or its smallest run of spaces.
 * With none yet, a tab for a kind of file written with tabs, else four spaces.
 */
export function indentOf(text: string, path: string): string {
  let spaces = 0;
  for (const line of text.split("\n", 400)) {
    if (line.startsWith("\t")) return "\t";
    const n = /^( +)[^ *]/.exec(line)?.[1]!.length;
    if (n && n > 1 && (spaces === 0 || n < spaces)) spaces = n;
  }
  if (spaces) return " ".repeat(spaces);
  return tabbed.test(path) ? "\t" : "    ";
}
