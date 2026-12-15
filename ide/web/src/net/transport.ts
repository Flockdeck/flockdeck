// What the client needs from a connection to a host. The window talks only to
// this, so the local socket, the sealed remote channel and the
// fake host used in tests are interchangeable.
import type { Code, Events, HelloResult, Methods, Reason } from "../../../proto/ts/proto.ts";

export type MethodName = keyof Methods;
export type EventName = keyof Events;

export class HostError extends Error {
  code: Code;
  detail: string | undefined;
  /** What a refusal is, from a host of minor 18 on; older hosts send none. */
  reason: Reason | undefined;
  constructor(code: Code, message: string, detail?: string, reason?: Reason) {
    super(message);
    this.name = "HostError";
    this.code = code;
    this.detail = detail;
    this.reason = reason;
  }
}

/** One byte stream the host opened. */
export interface HostStream {
  /**
   * Receives the bytes, including any that arrived before this call. Credit is
   * returned when the handler, or the promise it returns, finishes.
   */
  onData(handler: (chunk: Uint8Array<ArrayBuffer>) => void | Promise<void>): void;
  /**
   * Resolves when the host ends its direction and what it sent has been
   * handed to onData; rejects if the stream is reset. A stream that ended
   * with data no one has asked for stays pending until onData is called.
   */
  readonly done: Promise<void>;
  /** Sends bytes within the window the host has given. */
  write(bytes: Uint8Array): Promise<void>;
  /** This client has no more to send. */
  close(): void;
  /** Abandons the stream. */
  cancel(): void;
}

export type ConnectionState =
  | { status: "connecting"; attempt: number }
  | { status: "connected"; hello: HelloResult }
  | { status: "disconnected"; attempt: number; lastSeen: Date | undefined; retryAt: Date }
  | { status: "unauthorized" }
  | { status: "outdated" };

/** A read sent behind hello. */
export interface PipelinedRead {
  method: MethodName;
  params: unknown;
}

export interface Transport {
  /** Over the relay, where each byte sent costs a phone data and battery. */
  readonly remote?: boolean;
  readonly state: ConnectionState;
  /** Called on every change of state. Returns the unsubscribe function. */
  watchState(listener: (state: ConnectionState) => void): () => void;
  call<M extends MethodName>(method: M, params: Methods[M]["params"]): Promise<Methods[M]["result"]>;
  /**
   * The reads to send behind hello on each new connection, without waiting
   * for its answer: those any role may make. A call for one of them as the
   * connection is made takes its answer; one from a host older than minor 5,
   * or left untaken, is let go. Returns the unsubscribe function.
   */
  pipeline?(reads: () => readonly PipelinedRead[]): () => void;
  stream(id: number): HostStream;
  on<E extends EventName>(event: E, listener: (data: Events[E]) => void): () => void;
  retryNow(): void;
  /**
   * Has the host send only these of the events listened to, from a host of
   * minor 4 on; undefined sends them all again. What the host held back
   * meanwhile is lost past a few seconds, so whoever widens it again reads
   * what it shows again.
   */
  narrow?(events: readonly EventName[] | undefined): void;
  close(): void;
}

/**
 * Reads a whole stream into one buffer. With size, the length the host said it
 * sends, a stream that ends short or long is refused: a file read cut short
 * would be saved over the whole one.
 */
export async function readAll(stream: HostStream, size?: number): Promise<Uint8Array<ArrayBuffer>> {
  const chunks: Uint8Array[] = [];
  stream.onData((c) => void chunks.push(c.slice()));
  await stream.done;
  // Our direction is closed too: the connection keeps a stream until both
  // are, so each file a window read stayed with it until it reconnected.
  stream.close();
  const out = new Uint8Array(chunks.reduce((n, c) => n + c.length, 0));
  if (size !== undefined && out.length !== size) throw new HostError("unavailable", "The file was cut short on the way. Open it again.");
  let at = 0;
  for (const c of chunks) {
    out.set(c, at);
    at += c.length;
  }
  return out;
}

/** Sends a whole body on a stream and waits for the host to accept it. */
export async function writeAll(stream: HostStream, bytes: Uint8Array): Promise<void> {
  stream.onData(() => {});
  await Promise.race([stream.write(bytes), stream.done]);
  stream.close();
  await stream.done;
}
