// The device list as the window reads it.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { DeviceList } from "../../proto/ts/proto.ts";
import { readDevices } from "../src/devices/model.ts";
import { HostError, type Transport } from "../src/net/transport.ts";

test("a device list that reads after a failure clears the failure", async () => {
  let fail = true;
  const transport = {
    call: async () => {
      if (fail) throw new HostError("unavailable", "Not connected");
      return { devices: [], self: "d1" } as unknown as DeviceList;
    },
  } as unknown as Transport;
  let list: DeviceList | undefined;
  let error: string | undefined;
  await readDevices(transport, (l) => (list = l), (e) => (error = e));
  assert.equal(error, "Not connected");
  fail = false;
  await readDevices(transport, (l) => (list = l), (e) => (error = e));
  assert.equal(error, undefined);
  assert.equal(list?.self, "d1");
});
