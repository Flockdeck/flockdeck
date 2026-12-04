// The placeholder client: it shows the shared controls until the window layout
// replaces it.
import { useState } from "preact/hooks";
import { Major, Minor } from "../../proto/ts/proto.ts";
import {
  Banner, Button, Card, Checkbox, Chip, Dialog, Input, ListRow, Logo, Placeholder, Segmented, Select,
  StripeButton, Switch, Tab, TreeRow,
} from "./controls/index.ts";

export function App() {
  const [open, setOpen] = useState(false);
  const [on, setOn] = useState(true);
  const [name, setName] = useState("retry-button");
  const [view, setView] = useState<"side" | "unified">("side");
  return (
    <main>
      <h1>
        <Logo /> Flockdeck
      </h1>
      <div>
        Protocol {Major}.{Minor}
      </div>
      <section>
        <Button variant="primary" onClick={() => setOpen(true)}>Start session</Button>
        <Button>Fetch</Button>
        <Button variant="danger">Remove</Button>
        <Button variant="link">Open the tab</Button>
        <Button variant="primary" disabledReason="No project is open">Start session</Button>
        <Button busyLabel="Fetching...">Fetch</Button>
      </section>
      <section>
        <Chip>orchard</Chip>
        <Chip remote>build-01</Chip>
        <StripeButton icon="files" name="Files" shortcut="Alt+1" active />
        <StripeButton icon="sessions" name="Sessions" shortcut="Alt+2" badge={2} />
        <StripeButton icon="changes" name="Changes" disabled />
        <Switch label="New worktree" checked={on} onChange={setOn} />
        <Checkbox label="address.ts" checked={on} onChange={setOn} />
        <Segmented
          label="Diff view"
          value={view}
          onChange={setView}
          options={[{ value: "side", label: "Side by side" }, { value: "unified", label: "Unified" }]}
        />
      </section>
      <section>
        <Input label="Branch" value={name} onInput={setName} />
        <Input label="Branch" value="main" error="A branch with this name exists" />
        <Select label="Model" value="" options={[{ value: "", label: "Claude's own default" }]} />
      </section>
      <section class="wide">
        <div class="tabs" role="tablist">
          <Tab title="submit.ts" selected focusedGroup />
          <Tab title="Move addresses" selected={false} waiting />
        </div>
        <TreeRow depth={0} expanded>▾ orchard</TreeRow>
        <TreeRow depth={1} selected>submit.ts</TreeRow>
        <ListRow title="Validate the address" lines={["waiting: Edit", "orchard-address"]} />
        <Placeholder>Loading files...</Placeholder>
        <Banner tone="warning" title="Disconnected">
          <Button small>Retry</Button>
        </Banner>
        <Card tone="error">Cannot open file</Card>
      </section>
      {open && (
        <Dialog
          title="End session?"
          onCancel={() => setOpen(false)}
          actions={
            <>
              <Button variant="primary-danger" onClick={() => setOpen(false)}>End session</Button>
              <Button initialFocus onClick={() => setOpen(false)}>Cancel</Button>
            </>
          }
        >
          <div>The process stops and the running turn is lost. The conversation can be resumed.</div>
        </Dialog>
      )}
    </main>
  );
}
