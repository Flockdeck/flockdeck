// A browser's push for tests: registrations kept by scope, each with its own subscription.
import { toBase64url } from "../src/net/remote/text.ts";
import type { PushBrowser } from "../src/notify/push.ts";

/** A relay's key, as the host hands it. */
export const vapid = toBase64url(new Uint8Array([4, 1, 2, 3]));

/** A browser whose registrations are kept by scope, each with its own subscription. */
export function fakeBrowser() {
  type Sub = { endpoint: string; options: { applicationServerKey: ArrayBuffer }; unsubscribe(): Promise<boolean> };
  const registrations = new Map<string, { scope: string; sub: Sub | null; closed: string[]; notices: string[]; pushManager: unknown; unregister(): Promise<boolean>; getNotifications(): Promise<{ close(): void }[]> }>();
  let n = 0;
  const browser = {
    serviceWorker: {
      register: async (_: string, o: { scope: string }) => {
        let r = registrations.get(o.scope);
        if (!r) {
          const reg = {
            scope: "https://app.example" + o.scope,
            sub: null as Sub | null,
            closed: [] as string[],
            notices: ["waiting"],
            pushManager: {
              getSubscription: async () => reg.sub,
              subscribe: async (opt: { applicationServerKey: Uint8Array }) =>
                (reg.sub = { endpoint: `https://push.example/${++n}`, options: { applicationServerKey: new Uint8Array(opt.applicationServerKey).buffer as ArrayBuffer }, unsubscribe: async () => ((reg.sub = null), true) }),
            },
            unregister: async () => registrations.delete(o.scope),
            getNotifications: async () => reg.notices.map((x) => ({ close: () => reg.closed.push(x) })),
          };
          registrations.set(o.scope, (r = reg));
        }
        return r;
      },
      // As a browser does: the registration with the longest scope the address is under.
      getRegistration: async (url: string) => [...registrations.values()].filter((r) => url.startsWith(new URL(r.scope).pathname)).sort((a, b) => b.scope.length - a.scope.length)[0],
    },
  };
  return { browser: browser as unknown as PushBrowser, registrations };
}
