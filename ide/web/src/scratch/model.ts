// Scratch files: a project's notes and snippets, which the host keeps in its
// own data folder rather than in a checkout. Tabs and requests name them by
// the checkout ScratchCheckout, so the editor, its language servers and the
// files methods treat them as any file; git and the rest leave them out.
import { ScratchCheckout } from "../../../proto/ts/proto.ts";

export { ScratchCheckout };

/** Whether a checkout is the project's scratch files. */
export const isScratch = (checkout: string) => checkout === ScratchCheckout;
