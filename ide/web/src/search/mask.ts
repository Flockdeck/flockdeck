// The file mask of Search and Replace in files: the globs that choose which
// files a text search reads, kept for each project in this window.
import { useState } from "preact/hooks";
import { MaxMaskBytes } from "../../../proto/ts/proto.ts";
import type { Storage } from "../app/storage.ts";
import { useApp } from "../app/ctx.ts";

const key = (projectId: string) => "flockdeck.searchMask." + projectId;

/** Shown in an empty mask field: what a mask looks like. */
export const maskExample = "*.go, !vendor/";

const readMask = (storage: Storage, projectId: string): string => {
  const m = storage.getItem(key(projectId)) ?? "";
  return m.length <= MaxMaskBytes ? m : "";
};

const writeMask = (storage: Storage, projectId: string, mask: string): void => storage.setItem(key(projectId), mask);

/**
 * The mask that takes every file under dir, a path from the top of the
 * project, or undefined if a mask cannot say it: a mask splits at commas,
 * trims spaces, reads a leading ! as leaving out, and *, ? and [ as
 * wildcards.
 */
export function folderMask(dir: string): string | undefined {
  const mask = dir.replace(/^\/+|\/+$/g, "") + "/";
  if (mask === "/" || /[,*?[]/.test(mask) || mask.startsWith("!") || /^\s|\s\/|\/\s/.test(mask)) return undefined;
  return new TextEncoder().encode(mask).length <= MaxMaskBytes ? mask : undefined;
}

/**
 * The project's mask, and what changes it and keeps the change. start, as
 * Find in folder gives, is used instead of the kept mask until it is changed.
 */
export function useMask(projectId: string | undefined, start?: string): [string, (mask: string) => void] {
  const app = useApp();
  const [mask, setMask] = useState(() => start ?? (projectId ? readMask(app.storage, projectId) : ""));
  return [
    mask,
    (m) => {
      setMask(m);
      if (projectId) writeMask(app.storage, projectId, m);
    },
  ];
}

/** How a text search reads its query: Match case, Whole word and Regex. */
export interface SearchModes {
  caseSensitive: boolean;
  wholeWord: boolean;
  regex: boolean;
}

const modesKey = "flockdeck.searchModes";

/** The modes kept in this window, all off at first. */
export function readModes(storage: Storage): SearchModes {
  const kept = storage.getItem(modesKey) ?? "";
  return { caseSensitive: kept.includes("c"), wholeWord: kept.includes("w"), regex: kept.includes("r") };
}

const writeModes = (storage: Storage, m: SearchModes): void =>
  storage.setItem(modesKey, (m.caseSensitive ? "c" : "") + (m.wholeWord ? "w" : "") + (m.regex ? "r" : ""));

/**
 * The search modes, and what changes one and keeps the change, so that Find
 * in files and Replace in files open as they were last left. start, as
 * Replace... gives from Find in files, is used instead of the kept modes.
 */
export function useModes(start?: Partial<SearchModes>): [SearchModes, (patch: Partial<SearchModes>) => void] {
  const app = useApp();
  const [modes, setModes] = useState<SearchModes>(() => ({ ...readModes(app.storage), ...defined(start) }));
  return [
    modes,
    (patch) => {
      const next = { ...modes, ...patch };
      setModes(next);
      writeModes(app.storage, next);
    },
  ];
}

const defined = (m: Partial<SearchModes> | undefined): Partial<SearchModes> => {
  const out: Partial<SearchModes> = {};
  for (const k of ["caseSensitive", "wholeWord", "regex"] as const) if (m?.[k] !== undefined) out[k] = m[k];
  return out;
};
