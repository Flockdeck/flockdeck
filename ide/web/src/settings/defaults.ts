// The settings the window draws with before the host has answered, apart
// from model.ts so that the controller does not load the shortcut tables.
import type { Settings } from "../../../proto/ts/proto.ts";

export const defaults: Settings = {
  accent: "#5b83ff",
  shortcuts: {},
  macShortcuts: {},
  updateCheck: true,
  terminal: { fontSize: 12.5, scrollback: 10000, cursor: "block", cursorBlink: true },
  history: { keepDays: 30, maxMB: 256 },
  editor: { foldGutter: true, inlayHints: false, stickyLines: true },
  todo: ["TODO", "FIXME", "HACK", "XXX"],
  debug: { jsDebug: "" },
  memoryAsk: true,
};

/** Whether the window runs on a Mac, where Mod is Cmd and Option types characters. */
export const onMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
