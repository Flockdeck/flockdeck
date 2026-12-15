// "Download" of the file menu: the file's bytes from the host, handed to the
// browser to save. It runs inside the same channel as everything else.
import { readAll, type Transport } from "../net/transport.ts";

export async function download(transport: Transport, ref: { projectId: string; checkout: string; path: string }) {
  const r = await transport.call("files.download", ref);
  return readAll(transport.stream(r.stream), r.size);
}

export function saveToBrowser(name: string, bytes: Uint8Array<ArrayBuffer>): void {
  // Never a type the browser would open as a page of this origin.
  const url = URL.createObjectURL(new Blob([bytes], { type: "application/octet-stream" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  // The page's own timer, which ends with the page.
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
