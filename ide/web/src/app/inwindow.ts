// Whether this page is the desktop app's own window. Kept apart from the device
// texts so the entry, which asks, does not carry them.
export function inDesktopWindow(search = globalThis.location?.search ?? ""): boolean {
  return new URLSearchParams(search).get("window") === "app";
}
