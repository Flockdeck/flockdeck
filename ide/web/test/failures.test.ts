// What the window does when a call or a handler fails.
import { test } from "node:test";
import assert from "node:assert/strict";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError, type HostStream, type Transport } from "../src/net/transport.ts";
import { textSearch } from "../src/search/search.ts";
import { MaxSearchResults, type SearchHit } from "../../proto/ts/proto.ts";

const settle = () => new Promise((r) => setTimeout(r, 20));

/** A window on a fake host, where the named methods fail until they are taken out. */
async function window(...methods: string[]) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/o", { "a.txt": "a" });
  const transport = createClient(host.connect, { backoff: [0.01] });
  const failing = new Set(methods);
  const called: string[] = [];
  const call = transport.call.bind(transport);
  transport.call = ((m: never, p: never) => {
    called.push(m);
    return failing.has(m) ? Promise.reject(new HostError("internal", `${String(m)} broke`)) : call(m, p);
  }) as Transport["call"];
  const app = deskController(transport);
  await settle();
  return { host, project, app, failing, called, settle };
}

test("a failed git status is shown, and goes once it works", async () => {
  const x = await window("vcs.status");
  assert.equal(x.app.state.status, undefined);
  // A fault on the host, said as one: what to do, not its log line.
  assert.match(x.app.state.statusError ?? "", /^Something went wrong on .+\. Try again\./);
  x.failing.clear();
  await x.app.refreshStatus();
  assert.equal(x.app.state.statusError, undefined);
  assert.equal(typeof x.app.state.status, "object");
  x.app.dispose();
});

for (const [method, said] of [
  ["settings.get", /settings/i],
  ["requests.list", /permission requests/i],
  ["files.watch", /changes on disk/i],
] as const) {
  test(`a failed ${method} is said`, async () => {
    const x = await window(method);
    assert.match(x.app.state.toast?.text ?? "", said);
    x.app.dispose();
  });
}

test("nothing is saved over settings that were never read", async () => {
  const x = await window("settings.get");
  assert.equal(await x.app.saveSettings({ accent: "#56c2a8" }), false);
  assert.ok(!x.called.includes("settings.set"));
  x.failing.clear();
  // The refused save reads them again, and the next one goes through.
  assert.equal(await x.app.saveSettings({ accent: "#56c2a8" }), false);
  assert.equal(await x.app.saveSettings({ accent: "#56c2a8" }), true);
  x.app.dispose();
});

test("a shell that does not open has no id to type into", async () => {
  const x = await window();
  const id = await x.app.openShell();
  assert.equal(id, x.app.state.dockActive);
  x.failing.add("term.open");
  assert.equal(await x.app.openShell(), undefined);
  x.app.dispose();
});

test("a closed shell, an ended session and a closed window drop their terminals", async () => {
  const x = await window();
  const gone: (string | undefined)[] = [];
  x.app.onTerminalGone((id) => gone.push(id));
  const shell = await x.app.openShell();
  await x.app.closeShell(shell!);
  const s = x.host.addSession(x.project.id, "one");
  await x.app.loadSessions();
  const term = x.app.state.sessions!.find((y) => y.id === s.id)!.termId;
  await x.app.transport.call("sessions.end", { id: s.id });
  await x.settle();
  x.app.dispose();
  assert.deepEqual(gone, [shell, term, undefined]);
});

test("a confirmation that opens the next dialog does not close it", async () => {
  const x = await window();
  const s = x.host.addSession(x.project.id, "one");
  await x.app.loadSessions();
  await x.app.buffers.open({ projectId: x.project.id, checkout: "", path: "a.txt" });
  const key = Object.keys(x.app.buffers.store.get().all)[0]!;
  x.app.buffers.edit(key, "changed");
  await x.app.closeProject(x.project.id);
  const first = x.app.state.dialog;
  assert.equal(first?.kind, "confirm", s.id);
  if (first?.kind === "confirm") await first.run();
  x.app.closeDialog(first);
  assert.equal(x.app.state.dialog?.kind, "unsaved");
  x.app.dispose();
});

test("a forgotten file drops its editors", async () => {
  const x = await window();
  x.app.buffers.editors.set("k", 1);
  x.app.buffers.editors.set("other", 3);
  x.app.buffers.forget("k");
  assert.deepEqual([...x.app.buffers.editors.keys()], ["other"]);
  x.app.dispose();
});

test("a stream handler that throws does not stall the stream", async (t) => {
  t.mock.method(console, "error", () => {});
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "big.txt": "x".repeat(900_000) });
  const client = createClient(host.connect);
  await settle();
  const r = await client.call("files.read", { projectId: p.id, path: "big.txt" });
  const stream = client.stream(r.stream);
  let chunks = 0;
  stream.onData(() => {
    if (chunks++ === 0) throw new Error("no");
  });
  await stream.done;
  assert.ok(chunks > 1, `${chunks} chunks`);
  client.close();
});

test("an unreadable search line loses that hit alone", async (t) => {
  t.mock.method(console, "error", () => {});
  let deliver!: (chunk: Uint8Array<ArrayBuffer>) => void;
  let end!: () => void;
  const stream = { onData: (h: typeof deliver) => (deliver = h), done: new Promise<void>((r) => (end = r)), cancel() {}, close() {} };
  const transport = { call: async () => ({ stream: 1 }), stream: () => stream as unknown as HostStream } as unknown as Transport;
  let hits: SearchHit[] = [];
  let state: unknown;
  textSearch(transport, { projectId: "p", checkout: "", query: "q", caseSensitive: false }, (h, s) => ([hits, state] = [h, s]));
  await settle();
  deliver(new TextEncoder().encode('{"line":1}\n{broken\n{"line":3}\n'));
  end();
  await settle();
  assert.deepEqual(hits.map((h) => h.line), [1, 3]);
  assert.equal(state, "done");
});

test("a search stops the host once it has as many hits as are shown", async () => {
  let deliver!: (chunk: Uint8Array<ArrayBuffer>) => void;
  let fail!: (e: Error) => void;
  let cancelled = 0;
  const stream = {
    onData: (h: typeof deliver) => (deliver = h),
    done: new Promise<void>((_, reject) => (fail = reject)),
    cancel() {
      cancelled++;
      fail(new Error("cancelled"));
    },
  };
  stream.done.catch(() => {});
  const transport = { call: async () => ({ stream: 1 }), stream: () => stream as unknown as HostStream } as unknown as Transport;
  const states: unknown[] = [];
  let hits: SearchHit[] = [];
  textSearch(transport, { projectId: "p", checkout: "", query: "q", caseSensitive: false }, (h, s) => ((hits = h), states.push(s)));
  await settle();
  const lines = Array.from({ length: MaxSearchResults + 10 }, (_, i) => JSON.stringify({ line: i })).join("\n") + "\n";
  deliver(new TextEncoder().encode(lines));
  deliver(new TextEncoder().encode('{"line":-1}\n'));
  await settle();
  assert.equal(cancelled, 1);
  assert.equal(hits.length, MaxSearchResults);
  // The cancel is this window's own doing, not an error to show.
  assert.equal(states.at(-1), "done");
});

test("a file that fails to open or save, and a search or file list that fails, say what to do and where the log has it", async () => {
  const x = await window("files.read", "files.search", "files.find");
  const { fileKey } = await import("../src/files/buffers.ts");
  const ref = { projectId: x.project.id, checkout: "", path: "a.txt" };
  await x.app.buffers.open(ref);
  // Not the host's log line, "something went wrong", but a sentence with a next step.
  const said = /^Something went wrong on .+\. Try again\. If it happens again, the Flockdeck log, under Settings, Help and logs, says what failed$/;
  assert.match(x.app.buffers.get(fileKey(ref))!.error!, said);
  x.failing.delete("files.read");
  await x.app.buffers.open(ref);
  x.failing.add("files.write");
  x.app.buffers.edit(fileKey(ref), "b");
  assert.equal(await x.app.buffers.save(fileKey(ref)), false);
  assert.match(x.app.buffers.get(fileKey(ref))!.saveError!, said);
  let state: unknown;
  textSearch(x.app.transport, { projectId: x.project.id, checkout: "", query: "q", caseSensitive: false }, (_, s) => (state = s));
  await x.settle();
  const { errorText } = await import("../src/app/errors.ts");
  assert.match(errorText((state as { error: unknown }).error, "home"), /^Something went wrong on home\./, "the search keeps what failed for the view to word");
});
