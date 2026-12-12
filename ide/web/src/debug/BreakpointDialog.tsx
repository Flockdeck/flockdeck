// A breakpoint's condition, hit count and log message, opened by a
// right-click on the line's dot or the gutter beside it, or by Ctrl+Shift+F8
// (Cmd+Shift+F8 on a Mac) on the line.
import { useState } from "preact/hooks";
import type { DialogSpec } from "../app/controller.ts";
import { useApp } from "../app/ctx.ts";
import { useAction } from "../app/action.ts";
import { useStore } from "../app/store.ts";
import { visible } from "../app/text.ts";
import { Button, Dialog, Input } from "../controls/index.ts";

export function BreakpointDialog({ d, close }: { d: Extract<DialogSpec, { kind: "breakpoint" }>; close: () => void }) {
  const app = useApp();
  const view = useStore(app.desk.debug.store);
  const was = view.breakpoints[d.path]?.find((b) => b.line === d.line);
  const off = view.unplaced[d.path]?.find((u) => u.line === d.line);
  const [condition, setCondition] = useState(was?.condition ?? "");
  const [hits, setHits] = useState(was?.hits ?? "");
  const [log, setLog] = useState(was?.log ?? "");
  const action = useAction();
  const save = () =>
    action.run(async () => {
      await app.desk.debug.setBreakpoint(d.path, { line: d.line, ...(condition.trim() && { condition }), ...(hits.trim() && { hits }), ...(log.trim() && { log }) });
      close();
    });
  const remove = () =>
    action.run(async () => {
      await app.desk.debug.removeBreakpoint(d.path, d.line);
      close();
    });
  return (
    <Dialog
      title={`${was ? "Breakpoint" : "New breakpoint"} on line ${d.line}`}
      onCancel={close}
      actions={
        <>
          <Button variant="primary" onClick={() => void save()}>
            {log.trim() ? "Set logpoint" : "Set breakpoint"}
          </Button>
          {was && (
            <Button variant="danger" onClick={() => void remove()}>
              Remove
            </Button>
          )}
          <Button onClick={close}>Cancel</Button>
        </>
      }
    >
      <form class="debug-bp-form" onSubmit={(e) => (e.preventDefault(), void save())}>
        {off && <p class="muted">The debugger did not set it: {visible(off.message ?? "")}</p>}
        <Input label="Condition: stop only when this is true, such as i > 10" value={condition} onInput={setCondition} />
        <Input label="Hit count: stop on this hit, such as 5, >= 5 or % 5 for every fifth" value={hits} onInput={setHits} />
        <Input label="Log message: write this instead of stopping, with values in braces, such as i is {i}" value={log} onInput={setLog} error={action.error} />
        <button type="submit" hidden />
      </form>
    </Dialog>
  );
}
