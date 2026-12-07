/** The indent the file already uses: a tab, or its smallest run of spaces, else four. */
export function indentOf(text: string): string {
  let spaces = 0;
  for (const line of text.split("\n", 400)) {
    if (line.startsWith("\t")) return "\t";
    const n = /^( +)[^ *]/.exec(line)?.[1]!.length;
    if (n && n > 1 && (spaces === 0 || n < spaces)) spaces = n;
  }
  return " ".repeat(spaces || 4);
}
