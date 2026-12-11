// Text a repository holds, such as a file's path, a branch, tag or remote
// name, or a commit's subject or author, can carry control and direction
// characters that make it read as other text. The page shows it through
// visible(), which spells those characters out. This finds a place that shows
// such a field without it, in the window's own source.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import assert from "node:assert/strict";

const fields = "path|branch|into|subject|author|email|tag|remote|upstream|renamedFrom|oldPath|pushed";
const chain = String.raw`[A-Za-z_$][\w$]*(?:[!?]?\.[A-Za-z_$][\w$]*|\[[^\]]*\])*`;
// A field, and a fallback shown in its place when it is empty.
const field = String.raw`${chain}[!?]?\.(?:${fields})!?(?:\s*(?:\|\||\?\?)\s*"[^"]*")?`;
const shown = [
  // In a template, as a JSX child, or as a prop that is shown or read out.
  new RegExp(String.raw`\$\{\s*${field}\s*\}`, "g"),
  new RegExp(String.raw`(?<![=\w$])\{\s*${field}\s*\}`, "g"),
  new RegExp(String.raw`\b(?:label|title|aria-label|placeholder|text|alt|detail)[=:]\s*\{?\s*${field}\s*\}?(?=[\s,}/>])`, "g"),
  // Fields joined into a list, which is text.
  new RegExp(String.raw`\.map\(\(?[\w$]+\)?\s*=>\s*${field}\s*\)\.join\(`, "g"),
  // A list field joined as it is.
  new RegExp(String.raw`\.(?:${fields})\.join\(`, "g"),
  // A name taken from a path: it is for showing, unless
  // marked as not shown. Passed to map, it names each of a list.
  /(?<!visible\()\bbaseOf\(/g,
  /\.map\(baseOf\)/g,
];

// The lines a "not shown" comment covers: the statement after it, with the
// lines indented under it and its closing line.
function notShown(lines: string[]): Set<number> {
  const out = new Set<number>();
  const indent = (l: string) => l.length - l.trimStart().length;
  lines.forEach((l, i) => {
    if (!/^\s*\/\/ not shown\b/.test(l)) return;
    const at = indent(l);
    for (let j = i + 1; j < lines.length; j++) {
      const t = lines[j]!.trim();
      if (j > i + 1 && (t === "" || indent(lines[j]!) < at || (indent(lines[j]!) === at && !/^[})\]]/.test(t)))) break;
      out.add(j);
    }
  });
  return out;
}

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? sources(join(dir, e.name)) : /\.tsx?$/.test(e.name) && !e.name.endsWith(".d.ts") ? [join(dir, e.name)] : [],
  );
}

/** Each place in text that shows a repository field without visible(). */
export function rawFields(text: string): string[] {
  const lines = text.split("\n");
  const skip = notShown(lines);
  return lines.flatMap((line, i) => {
    // A key or a data- attribute is an id, and a comment is not shown.
    if (skip.has(i) || /\bkey=|\bdata-[\w-]+=|^\s*(\/\/|\*)/.test(line)) return [];
    return shown.flatMap((re) => [...line.matchAll(re)].map((m) => `${i + 1}: ${m[0]}`));
  });
}

test("the check finds a field shown as it is, and passes one through visible() or used as an id", () => {
  assert.deepEqual(rawFields("<b>{f.path}</b>"), ["1: {f.path}"]);
  assert.deepEqual(rawFields('`gone: ${stale.map((w) => w.path).join(", ")}`'), ["1: .map((w) => w.path).join("]);
  assert.deepEqual(rawFields('`gone: ${stale.map((w) => visible(w.path)).join(", ")}`'), []);
  assert.deepEqual(rawFields('<b>{m.into || "HEAD"}</b>'), ['1: {m.into || "HEAD"}']);
  assert.deepEqual(rawFields("title: `Delete ${tab.path}?`"), ["1: ${tab.path}"]);
  assert.deepEqual(rawFields("<Checkbox label={c.path} />"), ["1: label={c.path}"]);
  assert.deepEqual(rawFields("const name = baseOf(path);"), ["1: baseOf("]);
  assert.deepEqual(rawFields('`on ${last.pushed.join(", ")}`'), ['1: .pushed.join(']);
  assert.deepEqual(rawFields('`on ${last.pushed.map(visible).join(", ")}`'), []);
  assert.deepEqual(rawFields('{s.files.map(baseOf).join(", ")}'), ["1: .map(baseOf)"]);
  assert.deepEqual(rawFields("<b>{visible(f.path)}</b> `${visible(w.branch)}` {visible(baseOf(p))}"), []);
  assert.deepEqual(rawFields("<li key={f.path}>"), []);
  assert.deepEqual(rawFields("<Row path={f.path} />"), []);
  assert.deepEqual(rawFields("// not shown: an id\nconst k = `${f.path}#${i}`;\nconst n = `${f.path}`;"), ["3: ${f.path}"]);
  assert.deepEqual(rawFields("  // not shown\n  function id(t) {\n    return `${t.path}`;\n  }\n  `${t.path}`"), ["5: ${t.path}"]);
});

test("every repository field the window shows goes through visible()", () => {
  // The fake host is a test's stand-in, not the window.
  const found = sources("src").filter((f) => !f.replaceAll("\\", "/").endsWith("net/fake.ts")).flatMap((f) => rawFields(readFileSync(f, "utf8")).map((at) => `${f.replaceAll("\\", "/")}:${at}`));
  assert.deepEqual(found, []);
});
