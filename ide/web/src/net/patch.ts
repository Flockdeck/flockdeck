// Patches: a large answer that changed a little since the one the window holds
// comes as the changes to it (ide/proto/control.go, Patch).
import type { Patch, Splice } from "../../../proto/ts/proto.ts";

/**
 * The answer held, a JSON object, made new by patch, or undefined when the
 * patch does not fit it. held is not changed.
 */
export function applyPatch(held: unknown, patch: Patch): Record<string, unknown> | undefined {
  if (!isObject(held)) return undefined;
  const out: Record<string, unknown> = { ...held };
  for (const [name, splices] of Object.entries(patch.splice ?? {})) {
    const was = out[name];
    if (!Array.isArray(was)) return undefined;
    const now = spliced(was, splices);
    if (!now) return undefined;
    out[name] = now;
  }
  for (const [name, value] of Object.entries(patch.set ?? {})) out[name] = value;
  for (const name of patch.unset ?? []) delete out[name];
  return out;
}

// One pass: each splice's at is its index in the new array, which is how many
// elements are out so far once the unchanged ones before it are copied.
function spliced(was: unknown[], splices: Splice[]): unknown[] | undefined {
  const out: unknown[] = [];
  let from = 0;
  for (const s of splices) {
    const keep = s.at - out.length;
    const del = s.del ?? 0;
    if (keep < 0 || from + keep + del > was.length) return undefined;
    for (let i = 0; i < keep; i++) out.push(was[from + i]);
    from += keep + del;
    for (const e of s.ins ?? []) out.push(e);
  }
  for (let i = from; i < was.length; i++) out.push(was[i]);
  return out;
}

/**
 * The patch that makes now from was, as the host makes it
 * (ide/internal/api/patch.go), or undefined when either is not an object or
 * the patch would cost more than half of now. The fake host uses it.
 */
export function makePatch(was: unknown, now: unknown): Patch | undefined {
  if (!isObject(was) || !isObject(now)) return undefined;
  const patch: Patch = {};
  for (const [name, value] of Object.entries(now)) {
    const before = was[name];
    if (name in was && JSON.stringify(before) === JSON.stringify(value)) continue;
    if (Array.isArray(before) && Array.isArray(value)) (patch.splice ??= {})[name] = splicesBetween(before, value);
    else (patch.set ??= {})[name] = value;
  }
  for (const name of Object.keys(was)) if (!(name in now)) (patch.unset ??= []).push(name);
  return JSON.stringify(patch).length > JSON.stringify(now).length / 2 ? undefined : patch;
}

function splicesBetween(a: unknown[], b: unknown[]): Splice[] {
  const as = a.map((e) => JSON.stringify(e));
  const bs = b.map((e) => JSON.stringify(e));
  const ahead = (list: string[]) => {
    const n = new Map<string, number>();
    for (const e of list) n.set(e, (n.get(e) ?? 0) + 1);
    return n;
  };
  const aheadA = ahead(as);
  const aheadB = ahead(bs);
  const take = (n: Map<string, number>, e: string) => n.set(e, n.get(e)! - 1);
  const out: Splice[] = [];
  let cur: Splice | undefined;
  const edit = (j: number) => cur ?? (out.push((cur = { at: j })), cur);
  let i = 0;
  let j = 0;
  while (i < as.length || j < bs.length) {
    if (i < as.length && j < bs.length && as[i] === bs[j]) {
      take(aheadA, as[i++]!);
      take(aheadB, bs[j++]!);
      cur = undefined;
    } else if (i < as.length && (j === bs.length || !aheadB.get(as[i]!) || (aheadA.get(bs[j]!) ?? 0) > 0)) {
      take(aheadA, as[i++]!);
      const s = edit(j);
      s.del = (s.del ?? 0) + 1;
    } else {
      take(aheadB, bs[j]!);
      (edit(j).ins ??= []).push(b[j]);
      j++;
    }
  }
  return out;
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}
