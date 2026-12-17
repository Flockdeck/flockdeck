// The lines over an open session, on the desktop and the phone: its limit, a
// stall and its helpers. They load the first time a session shows, alongside
// its terminal's code, which it waits for anyway; until then they show nothing.
// None of them reads what a working session changes at each tool it runs.
import { lazy } from "../app/lazy.tsx";
import { quietOnActivity } from "./quiet.ts";

export const LimitNotice = quietOnActivity(lazy(() => import("../limits/LimitNotice.tsx").then((m) => m.LimitNotice), ""));
export const StuckNotice = quietOnActivity(lazy(() => import("./StuckNotice.tsx").then((m) => m.StuckNotice), ""));
export const HelpersLine = quietOnActivity(lazy(() => import("./Helpers.tsx").then((m) => m.HelpersLine), ""));
