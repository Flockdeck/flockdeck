// The streams a window closes on its side. A connection keeps a stream until
// both sides have closed it, so one the window never closes stays held.
import { decodeFrame } from "../src/net/frames.ts";
import type { Connect } from "../src/net/client.ts";
import { FrameClose } from "../../proto/ts/proto.ts";

export function closesSent(connect: Connect): { connect: Connect; closed: number[] } {
  const closed: number[] = [];
  return {
    closed,
    connect: (handlers) => {
      const socket = connect(handlers);
      return {
        ...socket,
        send: (bytes) => {
          const f = decodeFrame(bytes);
          if (f?.type === FrameClose) closed.push(f.stream);
          socket.send(bytes);
        },
      };
    },
  };
}
