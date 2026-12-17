// The lines over an open session, on the desktop and the phone: its limit, a
// stall and its helpers. They load the first time a session shows, alongside
// its terminal's code, which it waits for anyway; until then they show nothing.
import { lazy } from "../app/lazy.tsx";

export const LimitNotice = lazy(() => import("../limits/LimitNotice.tsx").then((m) => m.LimitNotice), "");
export const StuckNotice = lazy(() => import("./StuckNotice.tsx").then((m) => m.StuckNotice), "");
export const HelpersLine = lazy(() => import("./Helpers.tsx").then((m) => m.HelpersLine), "");
