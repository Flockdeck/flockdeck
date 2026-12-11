// A file as a branch or commit has it, beside the working copy.
import type { Transport } from "../net/transport.ts";
import { readAll } from "../net/transport.ts";
import { HostError } from "../net/transport.ts";
import { asText, type FileRef } from "../files/buffers.ts";
import { baseOf } from "../files/ops.ts";
import { shortId } from "../gitlog/model.ts";
import { visible } from "../app/text.ts";

/** One side of a comparison. */
export type Side = { kind: "text"; text: string } | { kind: "missing" } | { kind: "binary" };

/** The file at a ref: its side, the commit the ref named, and the file's name there. */
export interface AtRef {
  side: Side;
  commit: string;
  path: string;
}

const textSide = (bytes: Uint8Array): Side => {
  const text = asText(bytes);
  return text === undefined ? { kind: "binary" } : { kind: "text", text };
};

export async function readAtRef(transport: Transport, file: FileRef, ref: string): Promise<AtRef> {
  const r = await transport.call("vcs.fileAt", { ...file, ref });
  const side: Side = r.missing || r.stream === undefined ? { kind: "missing" } : textSide(await readAll(transport.stream(r.stream)));
  return { side, commit: r.commit, path: r.path };
}

/** The file on disk. */
export async function readWorking(transport: Transport, file: FileRef): Promise<Side> {
  try {
    const r = await transport.call("files.read", file);
    return textSide(await readAll(transport.stream(r.stream), r.size));
  } catch (e) {
    if (e instanceof HostError && e.code === "not_found") return { kind: "missing" };
    throw e;
  }
}

/** A branch by its name, a commit by its short id. */
export const refLabel = (ref: string) => (/^[0-9a-f]{40,64}$/.test(ref) ? `commit ${shortId(ref)}` : visible(ref));

/** What to show: the two texts with notes on them, or only a note. */
export type Comparison = { kind: "texts"; left: string; right: string; notes: string[] } | { kind: "note"; note: string };

/** How the file at a ref and the working copy compare. path is the file's name now. */
export function compare(path: string, ref: string, at: AtRef, working: Side): Comparison {
  const name = baseOf(path);
  const where = refLabel(ref);
  const left = at.side;
  if (left.kind === "missing" && working.kind === "missing") return { kind: "note", note: `Neither ${where} nor the working copy has ${name}.` };
  if (left.kind === "binary" || working.kind === "binary") {
    const on = left.kind === "binary" && working.kind === "binary" ? "on both sides" : left.kind === "binary" ? `on ${where}` : "in the working copy";
    return { kind: "note", note: `${name} is binary ${on}, so it cannot be compared as text.` };
  }
  const notes: string[] = [];
  if (left.kind === "missing") notes.push(`${where} has no ${name}.`);
  if (working.kind === "missing") notes.push(`The working copy has no ${name}.`);
  if (left.kind === "text" && at.path !== path) notes.push(`On ${where} it is ${at.path}.`);
  const a = left.kind === "text" ? left.text : "";
  const b = working.kind === "text" ? working.text : "";
  if (a === b) notes.push("No differences.");
  return { kind: "texts", left: a, right: b, notes };
}
