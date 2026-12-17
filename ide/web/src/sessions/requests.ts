// The permission requests Claude is waiting on, and this window's answers to them.
import type { PendingRequest, RequestAnswerParams } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import type { Answered } from "../phone/cards/model.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";

/** What goes with a decision: a reason, or a question's choice or own answer. */
export type AnswerExtra = Pick<RequestAnswerParams, "reason" | "choice" | "typed" | "answers">;

/** How many answered requests of one session are kept, newest first. */
export const settledKept = 20;

/**
 * How many answered requests are kept in all, newest first: as many as the
 * host keeps (maxClosed in internal/claude), so a window open all day holds
 * no more than one that has just read them.
 */
export const settledKeptAll = 100;

/**
 * The requests worth keeping: every open one, and the newest answered ones of
 * each session, up to settledKeptAll in all. Without this the list grows for
 * as long as the window is open, as sessions end and new ones start.
 */
export function keepRequests(list: PendingRequest[]): PendingRequest[] {
  const count = new Map<string, number>();
  const keep = new Set<PendingRequest>();
  let settled = 0;
  for (const r of [...list].sort((a, b) => b.openedAt.localeCompare(a.openedAt))) {
    if (r.outcome === "open") {
      keep.add(r);
      continue;
    }
    const n = count.get(r.sessionId) ?? 0;
    if (n < settledKept && settled < settledKeptAll) {
      keep.add(r);
      settled++;
    }
    count.set(r.sessionId, n + 1);
  }
  return list.filter((r) => keep.has(r));
}

/** What the requests need from the window. */
export interface RequestsWindow {
  readonly store: Store<Pick<State, "requests" | "requestsRead" | "answers">>;
  readonly transport: Pick<Transport, "call">;
  /** Says what a call that went unanswered means for the person. */
  failed(what: string, e: unknown): void;
}

export class Requests {
  #w: RequestsWindow;

  constructor(w: RequestsWindow) {
    this.#w = w;
  }

  async load(): Promise<void> {
    await this.#w.transport.call("requests.list", {}).then(
      (r) => this.#w.store.set({ requests: r.requests ?? [], requestsRead: true }),
      (e) => {
        this.#w.store.set({ requests: [], requestsRead: true });
        this.#w.failed("Waiting permission requests could not be listed", e);
      },
    );
  }

  /** A request opened or changed on the host. */
  changed(r: PendingRequest): void {
    this.#w.store.set((s) => {
      const requests = keepRequests(s.requests.some((x) => x.id === r.id) ? s.requests.map((x) => (x.id === r.id ? r : x)) : [...s.requests, r]);
      const answers = Object.fromEntries(Object.entries(s.answers).filter(([id]) => requests.some((x) => x.id === id)));
      return { requests, answers };
    });
  }

  /** Sends a device's decision. What came of it arrives with the request. */
  async answer(id: string, mine: Answered, extra: AnswerExtra = {}): Promise<void> {
    const r = await this.#w.transport.call("requests.answer", { id, decision: mine.decision, ...extra });
    // Kept only once the host took it.
    this.#w.store.set((s) => ({ answers: { ...s.answers, [id]: mine } }));
    // The change may have arrived first, and may have moved on from this reply.
    const held = this.#w.store.get().requests.find((x) => x.id === id);
    if (!held || held.outcome === "open") this.changed(r);
  }
}
