// The phone's place, for a view deep in a tab that sends the reader to another tab.
import { createContext } from "preact";
import type { Store } from "../../app/store.ts";
import type { Nav } from "./nav.ts";

export const PhoneNav = createContext<Store<Nav> | undefined>(undefined);
