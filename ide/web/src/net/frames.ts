// The binary framing of ide/proto/frame.go: one WebSocket message per frame,
// a type byte, a big-endian stream id, then the payload.
import { FrameClose, FrameControl, FrameData, FrameReset, FrameWindow, HeaderSize, MaxControl, MaxData } from "../../../proto/ts/proto.ts";

export interface Frame {
  type: number;
  stream: number;
  payload: Uint8Array<ArrayBuffer>;
}

export function encodeFrame(type: number, stream: number, payload: Uint8Array = new Uint8Array()): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(HeaderSize + payload.length);
  out[0] = type;
  new DataView(out.buffer).setUint32(1, stream);
  out.set(payload, HeaderSize);
  return out;
}

/** Returns undefined for anything the protocol does not allow. */
export function decodeFrame(bytes: Uint8Array<ArrayBuffer>): Frame | undefined {
  if (bytes.length < HeaderSize) return undefined;
  const type = bytes[0]!;
  const stream = new DataView(bytes.buffer, bytes.byteOffset).getUint32(1);
  const payload = bytes.subarray(HeaderSize);
  if (payload.length > (type === FrameData ? MaxData : MaxControl)) return undefined;
  if (type === FrameControl) return stream === 0 ? { type, stream, payload } : undefined;
  if (type !== FrameData && type !== FrameWindow && type !== FrameClose && type !== FrameReset) return undefined;
  if (stream === 0 || (type === FrameWindow && payload.length !== 4)) return undefined;
  return { type, stream, payload };
}

export function windowFrame(stream: number, credit: number): Uint8Array<ArrayBuffer> {
  const b = new Uint8Array(4);
  new DataView(b.buffer).setUint32(0, credit);
  return encodeFrame(FrameWindow, stream, b);
}

export const utf8 = (text: string): Uint8Array<ArrayBuffer> => new TextEncoder().encode(text);
