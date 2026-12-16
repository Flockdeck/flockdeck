// The protocol client: requests, events, byte streams with flow control, and
// reconnection. It is given the socket, so it does not care what carries it.
import { steady } from "../app/steady.ts";
import {
  FrameClose, FrameControl, FrameData, FrameReset, FrameWindow, Major, MaxControl, MaxData, Minor, StreamWindow,
  type Events, type HelloResult, type Methods, type Patch,
} from "../../../proto/ts/proto.ts";
import { cleanName } from "./remote/name.ts";
import { Answers, type Kept } from "./answers.ts";
import { applyPatch, canonicalDigest } from "./patch.ts";
import { decodeFrame, encodeFrame, utf8, windowFrame, type Frame } from "./frames.ts";
import { HostError, type ConnectionState, type EventName, type HostStream, type MethodName, type PipelinedRead, type Transport } from "./transport.ts";

export interface SocketHandlers {
  open(): void;
  message(bytes: Uint8Array<ArrayBuffer>): void;
  /** unauthorized: the host refused the token or origin. restarting: the relay
   * between them closed it as it restarts, and will be back within a minute. */
  close(unauthorized: boolean, restarting?: boolean): void;
  /** This socket is due to be replaced by a fresh one before it is cut. */
  replace?(): void;
}

export interface Socket {
  send(bytes: Uint8Array<ArrayBuffer>): void;
  close(): void;
}

export type Connect = (handlers: SocketHandlers) => Socket;

interface ClientOptions {
  clientVersion?: string;
  /** Seconds to wait before each reconnect attempt; the last one repeats. */
  backoff?: number[] | Delays;
  /** How long a replaced socket is given to answer what it was asked. */
  drainSeconds?: number;
  /** After this long with nothing heard, retryNow asks the host whether the connection still works. */
  quietSeconds?: number;
  /** How long that question is given before the connection counts as lost. */
  probeSeconds?: number;
  /** The connection reaches the host over the relay, as from a phone. */
  remote?: boolean;
}

/** A reconnect policy that is told how long each connection lasted. */
export interface Delays {
  /** Milliseconds to wait before the next try. */
  delay(): number;
  ended(readyMs: number): void;
  /** The relay said it is restarting: the next tries come quickly, for about a minute. */
  restarting?(): void;
}

// One socket and what was asked on it. A replaced socket keeps its own until
// it has been answered.
interface Link {
  socket: Socket;
  pending: Map<number, Pending>;
  streams: Map<number, Stream>;
  dead: boolean;
  /** Set while draining: closes it once nothing is outstanding. */
  settled?: () => void;
  /** The reads sent behind hello, by method and params, until taken or let go. */
  early?: Map<string, Promise<never>>;
}

class Stream implements HostStream {
  readonly done: Promise<void>;
  #resolve!: () => void;
  #reject!: (e: Error) => void;
  #handler: ((chunk: Uint8Array<ArrayBuffer>) => void | Promise<void>) | undefined;
  #queued: Uint8Array<ArrayBuffer>[] = [];
  #delivery: Promise<void> = Promise.resolve();
  #credit = StreamWindow;
  #waiting: (() => void)[] = [];
  #failed: Error | undefined;
  #sendClosed = false;
  #ended = false;
  private id: number;
  private send: (bytes: Uint8Array<ArrayBuffer>) => void;
  private forget: () => void;

  constructor(id: number, send: (bytes: Uint8Array<ArrayBuffer>) => void, forget: () => void) {
    this.id = id;
    this.send = send;
    this.forget = forget;
    this.done = new Promise((resolve, reject) => {
      this.#resolve = resolve;
      this.#reject = reject;
    });
    this.done.catch(() => {}); // whoever awaits it sees the error
  }

  onData(handler: (chunk: Uint8Array<ArrayBuffer>) => void | Promise<void>): void {
    this.#handler = handler;
    const queued = this.#queued.splice(0);
    for (const chunk of queued) this.#deliver(chunk);
    // A stream that ended before anyone read it is done once they have.
    if (this.#ended && queued.length) void this.#delivery.then(() => this.#resolve());
  }

  #deliver(chunk: Uint8Array<ArrayBuffer>): void {
    const handler = this.#handler!;
    this.#delivery = this.#delivery.then(async () => {
      if (this.#failed) return;
      // A throw that escaped would reject every delivery after this one.
      try {
        await handler(chunk);
      } catch (e) {
        console.error("A stream handler failed", e);
      }
      if (!this.#ended) this.send(windowFrame(this.id, chunk.length));
    });
  }

  async write(bytes: Uint8Array): Promise<void> {
    let at = 0;
    while (at < bytes.length) {
      if (this.#failed) throw this.#failed;
      if (this.#credit === 0) {
        await new Promise<void>((r) => this.#waiting.push(r));
        continue;
      }
      const n = Math.min(this.#credit, MaxData, bytes.length - at);
      this.#credit -= n;
      this.send(encodeFrame(FrameData, this.id, bytes.subarray(at, at + n)));
      at += n;
    }
  }

  close(): void {
    if (this.#sendClosed || this.#failed) return;
    this.#sendClosed = true;
    this.send(encodeFrame(FrameClose, this.id));
    if (this.#ended) this.forget();
  }

  cancel(): void {
    if (this.#failed) return;
    this.send(encodeFrame(FrameReset, this.id, utf8(JSON.stringify({ code: "unavailable", message: "cancelled" }))));
    this.fail(new HostError("unavailable", "cancelled"));
  }

  fail(error: Error): void {
    if (this.#failed) return;
    this.#failed = error;
    this.#queued = [];
    this.#waiting.splice(0).forEach((r) => r());
    this.#reject(error);
    this.forget();
  }

  receive(frame: Frame): void {
    if (frame.type === FrameData) {
      const chunk = frame.payload.slice();
      if (this.#handler) this.#deliver(chunk);
      else this.#queued.push(chunk);
    } else if (frame.type === FrameWindow) {
      this.#credit += new DataView(frame.payload.buffer, frame.payload.byteOffset).getUint32(0);
      this.#waiting.splice(0).forEach((r) => r());
    } else if (frame.type === FrameClose) {
      this.#ended = true;
      // Chunks that came before anyone read them are read first: done waits for onData.
      if (this.#handler || !this.#queued.length) void this.#delivery.then(() => this.#resolve());
      if (this.#sendClosed) this.forget();
    } else {
      let e: { code?: HostError["code"]; message?: string; detail?: string; reason?: HostError["reason"] } = {};
      try {
        e = JSON.parse(new TextDecoder().decode(frame.payload));
      } catch {
        // an unreadable reason still ends the stream
      }
      this.fail(new HostError(e.code ?? "internal", e.message ?? "The stream failed", e.detail, e.reason));
    }
  }
}

interface Pending {
  resolve: (value: never) => void;
  reject: (error: Error) => void;
  /** The method and params, under which a large answer is kept. */
  key: string;
  /** The answer kept for them when asked, whose digest the request named. */
  kept: Kept | undefined;
  /** To ask again for the whole answer when a patch to kept does not fit. */
  again: () => Promise<never>;
}

export function createClient(connect: Connect, options: ClientOptions = {}): Transport {
  // These are the window's on this computer, whose tries at a host that is
  // down are refused at once: the first come soon, so that a host back half a
  // second after a restart or an update is not left a second or three before
  // the window tries again.
  const backoff = options.backoff ?? [0.25, 0.5, 1, 2, 4, 8, 15];
  const listeners = new Map<string, Set<(data: never) => void>>();
  const watchers = new Set<(state: ConnectionState) => void>();
  let state: ConnectionState = { status: "connecting", attempt: 0 };
  let current: Link | undefined;
  // Where the last answer came from. A stream id in it means that link's
  // stream: ids start again on each connection.
  let answered: Link | undefined;
  let successor: Link | undefined;
  const draining = new Set<Link>();
  let nextId = 1;
  let attempt = 0;
  // lastSeen is shown; heardAt and readyAt measure, by a clock not set back.
  let lastSeen: Date | undefined;
  let heardAt = -Infinity;
  let readyAt: number | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let closed = false;
  const answers = new Answers();
  let pipelined: (() => readonly PipelinedRead[]) | undefined;

  const setState = (next: ConnectionState) => {
    state = next;
    watchers.forEach((w) => w(next));
  };

  const drop = (link: Link) => {
    if (link.dead) return;
    link.dead = true;
    draining.delete(link);
    const gone = new HostError("unavailable", "The connection was lost");
    for (const p of link.pending.values()) p.reject(gone);
    link.pending.clear();
    for (const s of [...link.streams.values()]) s.fail(gone);
    link.streams.clear();
  };

  const streamFor = (link: Link, id: number): Stream => {
    let s = link.streams.get(id);
    if (!s) {
      s = new Stream(
        id,
        (bytes) => !link.dead && link.socket.send(bytes),
        () => {
          link.streams.delete(id);
          link.settled?.();
        },
      );
      link.streams.set(id, s);
    }
    return s;
  };

  const keyOf = (method: string, p: string | undefined) => `${method} ${p}`;
  const request = (link: Link, method: string, params: unknown): Promise<never> =>
    new Promise((resolve, reject) => {
      const id = nextId++;
      // The params are written once: they serve as the key too.
      const p = JSON.stringify(params);
      const key = keyOf(method, p);
      const kept = answers.get(key);
      const have = kept ? `,"have":${JSON.stringify(kept.digest)}` : "";
      const payload = utf8(`{"id":${id},"method":${JSON.stringify(method)}${p === undefined ? "" : `,"params":${p}`}${have}}`);
      // The host reads no larger frame, and closes the connection on one.
      if (payload.length > MaxControl) return reject(new HostError("too_large", "That is too large to send to the machine at once"));
      const again = () => {
        answers.delete(key);
        return request(link, method, params);
      };
      link.pending.set(id, { resolve, reject, key, kept, again });
      link.socket.send(encodeFrame(FrameControl, 0, payload));
    });

  type Message = {
    id?: number;
    result?: unknown;
    error?: { code: HostError["code"]; message: string; detail?: string; reason?: HostError["reason"] };
    event?: string;
    data?: unknown;
    digest?: string;
    same?: boolean;
    patch?: Patch;
  };
  const control = (link: Link, payload: Uint8Array) => {
    let msg: Message;
    const text = new TextDecoder().decode(payload);
    try {
      msg = JSON.parse(text);
    } catch {
      return;
    }
    if (msg.event !== undefined) {
      // A draining link's events also arrive on the one that replaced it.
      if (link === current) listeners.get(msg.event)?.forEach((l) => l(msg.data as never));
      return;
    }
    const p = msg.id === undefined ? undefined : link.pending.get(msg.id);
    if (!p) return;
    link.pending.delete(msg.id!);
    answered = link;
    if (msg.error) p.reject(new HostError(msg.error.code, msg.error.message, msg.error.detail, msg.error.reason));
    else if (msg.same) {
      // Read again from the text, so no one shares the object with its next caller.
      if (p.kept) p.resolve(((JSON.parse(p.kept.text) as Message).result ?? {}) as never);
      else p.reject(new HostError("internal", "The reply from the machine was lost. Try again."));
    } else if (msg.patch) {
      // Used only once it is what the host has, written as the host checks it:
      // a patch that went wrong anywhere reads the whole answer instead.
      const { patch, digest } = msg;
      const result = p.kept && applyPatch((JSON.parse(p.kept.text) as Message).result, patch);
      void (async () => (result && digest && (await canonicalDigest(result).catch(() => "")) === patch.check ? result : undefined))().then((checked) => {
        if (!checked) return p.again().then(p.resolve, p.reject);
        answers.put(p.key, { digest: digest!, text: JSON.stringify({ result: checked }) });
        p.resolve(checked as never);
      });
    } else {
      if (msg.digest) answers.put(p.key, { digest: msg.digest, text });
      p.resolve((msg.result ?? {}) as never);
    }
    link.settled?.();
  };

  const ended = () => {
    if (readyAt !== undefined && !Array.isArray(backoff)) backoff.ended(steady() - readyAt);
    readyAt = undefined;
  };

  // The host sends a link only the events with a listener (events.want, since
  // minor 4). A listener of a new event names it again.
  const wantsEvents = (hello: HelloResult) => hello.minor >= 4;
  // Since minor 5 the host serves what follows hello before its answer.
  const pipelines = (hello: HelloResult) => hello.minor >= 5;
  let only: ReadonlySet<string> | undefined;
  const want = (link: Link) => void request(link, "events.want", { events: [...listeners.keys()].filter((e) => !only || only.has(e)) }).catch(() => {});
  let wantSoon = false;
  const wantAgain = () => {
    if (wantSoon) return;
    wantSoon = true;
    queueMicrotask(() => {
      wantSoon = false;
      if (state.status === "connected" && wantsEvents(state.hello) && current && !current.dead) want(current);
    });
  };

  // Moves to a ready successor, and gives the old link time to be answered.
  const take = (link: Link, hello: HelloResult) => {
    const old = current;
    ended();
    current = link;
    successor = undefined;
    attempt = 0;
    readyAt = heardAt = steady();
    lastSeen = new Date();
    if (old) {
      draining.add(old);
      const finish = () => {
        clearTimeout(limit);
        old.settled = undefined;
        drop(old);
        old.socket.close();
      };
      const limit = setTimeout(finish, (options.drainSeconds ?? 30) * 1000);
      // Whoever was answered may ask for a stream next, so look a turn later.
      old.settled = () => setTimeout(() => !old.dead && old.pending.size === 0 && old.streams.size === 0 && finish());
      setState({ status: "connected", hello });
      old.settled?.();
    } else setState({ status: "connected", hello });
  };

  const dial = (replacing: boolean) => {
    const link: Link = { socket: undefined as unknown as Socket, pending: new Map(), streams: new Map(), dead: false };
    if (replacing) successor = link;
    else {
      current = link;
      answered = undefined;
      setState({ status: "connecting", attempt });
    }
    const live = () => !link.dead && (link === current || link === successor);
    link.socket = connect({
      open: () => {
        if (!live()) return;
        const hello = request(link, "hello", { major: Major, minor: Minor, clientVersion: options.clientVersion ?? "dev" });
        // The first reads go behind hello, a round trip sooner than its answer.
        const early = new Map<string, Promise<never>>();
        for (const r of pipelined?.() ?? []) {
          const answer = request(link, r.method, r.params);
          answer.catch(() => {});
          early.set(keyOf(r.method, JSON.stringify(r.params)), answer);
        }
        if (early.size) link.early = early;
        hello.then(
          (hello: HelloResult) => {
            if (!live()) return;
            // The host chose it, and it is shown (ide/docs/channel.md section 5.4).
            hello.machine = cleanName(hello.machine);
            if (hello.major !== Major) return stop({ status: "outdated" });
            // An older host may have refused them; they are asked again.
            if (!pipelines(hello)) link.early = undefined;
            // What is not taken as the window reads on connecting would be stale later.
            else if (link.early) setTimeout(() => (link.early = undefined));
            if (wantsEvents(hello)) want(link);
            if (link === successor) return take(link, hello);
            attempt = 0;
            readyAt = heardAt = steady();
            lastSeen = new Date();
            setState({ status: "connected", hello });
          },
          (e: HostError) => {
            if (!live()) return;
            if (e.code === "unauthorized") stop({ status: "unauthorized" });
            else if (e.code === "invalid") stop({ status: "outdated" });
            else link.socket.close();
          },
        );
      },
      message: (bytes) => {
        if (link.dead) return;
        const frame = decodeFrame(bytes);
        if (!frame) return;
        lastSeen = new Date();
        heardAt = steady();
        if (frame.type === FrameControl) control(link, frame.payload);
        else streamFor(link, frame.stream).receive(frame);
      },
      replace: () => {
        if (link === current && !successor && !closed && state.status === "connected") dial(true);
      },
      close: (unauthorized, restarting) => lost(link, unauthorized, restarting),
    });
  };

  // A socket that closed, or that stopped answering and was given up on.
  const lost = (link: Link, unauthorized: boolean, restarting = false) => {
    if (link.dead || closed) return;
    drop(link);
    // A successor that failed, or an old link that closed early, changes
    // nothing: the current one carries on.
    if (link === successor) {
      successor = undefined;
      return;
    }
    if (link !== current) return;
    ended();
    // A successor still on its way takes over as the connection.
    if (successor) {
      current = successor;
      successor = undefined;
      setState({ status: "connecting", attempt });
      return;
    }
    if (unauthorized) return setState({ status: "unauthorized" });
    if (restarting && !Array.isArray(backoff)) backoff.restarting?.();
    const wait = Array.isArray(backoff) ? backoff[Math.min(attempt, backoff.length - 1)]! * 1000 : backoff.delay();
    attempt++;
    timer = setTimeout(open, wait);
    setState({ status: "disconnected", attempt, lastSeen, retryAt: new Date(Date.now() + wait) });
  };

  // A phone that slept can come back to a socket that looks open and is
  // dead. Asking something cheap finds out; no answer in time ends it, and
  // the connection starts again, reading everything afresh.
  // A network change can wake the page several times at once (online,
  // pageshow, visibilitychange): one question is enough.
  let probing: Link | undefined;
  const probe = (link: Link) => {
    if (probing === link) return;
    probing = link;
    let answered = false;
    const late = setTimeout(() => {
      probing = undefined;
      if (answered || link !== current || link.dead) return;
      link.socket.close();
      lost(link, false);
    }, (options.probeSeconds ?? 4) * 1000);
    request(link, "projects.list", {}).then(
      () => {
        answered = true;
        probing = undefined;
        clearTimeout(late);
      },
      () => {},
    );
  };

  const open = () => {
    clearTimeout(timer);
    dial(false);
  };

  const stop = (final: ConnectionState) => {
    clearTimeout(timer);
    ended();
    for (const link of [current, successor, ...draining]) {
      if (!link) continue;
      drop(link);
      link.socket.close();
    }
    current = successor = undefined;
    setState(final);
  };

  open();

  return {
    remote: options.remote ?? false,
    get state() {
      return state;
    },
    watchState(listener) {
      watchers.add(listener);
      return () => watchers.delete(listener);
    },
    call<M extends MethodName>(method: M, params: Methods[M]["params"]): Promise<Methods[M]["result"]> {
      if (state.status !== "connected") return Promise.reject(new HostError("unavailable", "Not connected"));
      const sent = current!.early;
      const key = sent && keyOf(method, JSON.stringify(params));
      const early = key && sent.get(key);
      if (early) {
        sent.delete(key);
        return early;
      }
      return request(current!, method, params);
    },
    pipeline(reads) {
      pipelined = reads;
      return () => {
        if (pipelined === reads) pipelined = undefined;
      };
    },
    // Asked for as soon as the call that returned the id has been answered.
    stream: (id) => {
      const link = answered ?? current;
      if (link && !link.dead) return streamFor(link, id);
      const gone = new Stream(id, () => {}, () => {});
      gone.fail(new HostError("unavailable", "The connection was lost"));
      return gone;
    },
    on<E extends EventName>(event: E, listener: (data: Events[E]) => void) {
      let set = listeners.get(event);
      if (!set) {
        listeners.set(event, (set = new Set()));
        wantAgain();
      }
      set.add(listener as (data: never) => void);
      return () => void set.delete(listener as (data: never) => void);
    },
    narrow(events) {
      only = events && new Set(events);
      wantAgain();
    },
    retryNow() {
      if (state.status === "disconnected" || state.status === "unauthorized") return open();
      const quiet = steady() - heardAt >= (options.quietSeconds ?? 15) * 1000;
      if (state.status === "connected" && current && !current.dead && !successor && quiet) probe(current);
    },
    close() {
      closed = true;
      stop({ status: "disconnected", attempt: 0, lastSeen, retryAt: new Date() });
    },
  };
}
