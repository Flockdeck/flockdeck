// syncText puts a file's new text in the editor by changing only the lines
// that differ. Whatever path it takes, the editor then holds exactly the new
// text: any line ending, a byte order mark, an empty file, a last line with
// or without an ending, past the line diff's limit, and when the diff runs
// out of time.
import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { changesTo, keepEndings } from "../src/editor/buffertext.ts";

/** A small fixed-seed generator, so a failure can be run again. */
function rng(seed: number) {
  return () => {
    seed = (seed * 1103515245 + 12345) & 0x7fffffff;
    return seed / 0x7fffffff;
  };
}

const after = (from: string, to: string) => {
  const state = EditorState.create({ doc: from, extensions: keepEndings(from) });
  return state.update({ changes: changesTo(state, to) }).state.sliceDoc();
};

function randomText(r: () => number, eol: string, pool: readonly string[]): string {
  const lines = Array.from({ length: Math.floor(r() * 30) }, () => pool[Math.floor(r() * pool.length)]!);
  let text = lines.join(eol);
  if (r() < 0.5 && text !== "") text += eol;
  if (r() < 0.2) text = "﻿" + text;
  return text;
}

/** text with lines inserted, deleted and changed at random. */
function edit(r: () => number, text: string, eol: string, pool: readonly string[]): string {
  const lines = text.split(eol);
  for (let n = Math.floor(r() * 6); n > 0; n--) {
    const i = Math.floor(r() * (lines.length + 1));
    const kind = r();
    if (kind < 0.4) lines.splice(i, 0, pool[Math.floor(r() * pool.length)]!);
    else if (kind < 0.7) lines.splice(i, 1);
    else if (i < lines.length) lines[i] = pool[Math.floor(r() * pool.length)]!;
  }
  return lines.join(eol);
}

test("the editor holds exactly the new text, for any edit and line ending", () => {
  const r = rng(7);
  // Few distinct lines, so that the diff has repeats to get wrong; one with
  // a bare LF, which a CRLF file keeps inside a line.
  const pool = ["", "a", "b", "  x", "a\tb", "﻿", "é", "😀", "mid\nline"];
  for (const eol of ["\n", "\r\n"]) {
    for (let i = 0; i < 2000; i++) {
      const from = randomText(r, eol, pool);
      const to = r() < 0.1 ? randomText(r, eol, pool) : edit(r, from, eol, pool);
      assert.equal(after(from, to), to, JSON.stringify({ from, to }));
    }
  }
});

test("empty files and last lines either way", () => {
  for (const [from, to] of [
    ["", "x"],
    ["x", ""],
    ["", "\r\n"],
    ["a\r\nb", "a\r\nb\r\n"],
    ["a\r\nb\r\n", "a\r\nb"],
    ["﻿a\nb", "a\nb"],
    ["a\nb", "﻿a\nb"],
  ] as const) {
    assert.equal(after(from, to), to, JSON.stringify({ from, to }));
  }
});

test("past the line diff's limit, the shared start and end are kept and the rest replaced", () => {
  // More distinct lines than the diff has characters for.
  const from = Array.from({ length: 64000 }, (_, i) => `line ${i}`).join("\n");
  const to = from.replace("line 31000\n", "changed\nadded\n");
  assert.equal(after(from, to), to);
});

test("a diff that runs out of time still gives the whole new text", () => {
  const r = rng(11);
  const pool = Array.from({ length: 400 }, (_, i) => `l${i}`);
  const now = Date.now;
  // Every look at the clock is past the limit, so the diff goes crude at once.
  let t = now();
  let looked = 0;
  Date.now = () => (looked++, (t += 1000));
  try {
    for (let i = 0; i < 200; i++) {
      const from = Array.from({ length: 300 }, () => pool[Math.floor(r() * pool.length)]!).join("\r\n");
      const to = edit(r, edit(r, from, "\r\n", pool), "\r\n", pool);
      assert.equal(after(from, to), to);
    }
  } finally {
    Date.now = now;
  }
  // The diff looked at the clock past its start, so it was the timed-out path.
  assert.ok(looked > 200, `the clock was read ${looked} times`);
});
