// Where a view opens what it links to: a tab on the desk, or, inside the
// phone's history screens, the next screen on their stack.
import { createContext } from "preact";
import { useContext } from "preact/hooks";
import { useApp } from "./ctx.ts";
import type { Tab } from "./layout.ts";

export const Opener = createContext<((t: Tab) => void) | undefined>(undefined);

export function useOpen(): (t: Tab) => void {
  const app = useApp();
  return useContext(Opener) ?? ((t) => app.open(t));
}
