// The file mask of Search and Replace in files: the globs that choose which
// files a text search reads, kept for each project in this window.
import { useState } from "preact/hooks";
import { MaxMaskBytes } from "../../../proto/ts/proto.ts";
import type { Storage } from "../app/storage.ts";
import { useApp } from "../app/ctx.ts";

const key = (projectId: string) => "flockdeck.searchMask." + projectId;

/** Shown in an empty mask field: what a mask looks like. */
export const maskExample = "*.go, !vendor/";

export const readMask = (storage: Storage, projectId: string): string => {
  const m = storage.getItem(key(projectId)) ?? "";
  return m.length <= MaxMaskBytes ? m : "";
};

export const writeMask = (storage: Storage, projectId: string, mask: string): void => storage.setItem(key(projectId), mask);

/** The project's mask, and what changes it and keeps the change. */
export function useMask(projectId: string | undefined): [string, (mask: string) => void] {
  const app = useApp();
  const [mask, setMask] = useState(() => (projectId ? readMask(app.storage, projectId) : ""));
  return [
    mask,
    (m) => {
      setMask(m);
      if (projectId) writeMask(app.storage, projectId, m);
    },
  ];
}
