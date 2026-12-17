// Resolving the conflicts marked in a file's text, block by block: the merge
// editor's three panes on a computer, the blocks one under another with Keep
// on a phone. A git merge's conflicts and a merge of unsaved text with the
// disk's both come here.
import { Fragment, type ComponentChildren } from "preact";
import { useMemo, useRef, useState } from "preact/hooks";
import { Announce, Banner, Button, Placeholder } from "../controls/index.ts";
import { plural } from "../app/text.ts";
import { useApp } from "../app/ctx.ts";
import { MergeEditor } from "../editor/views.ts";
import { hunks, keep, sideName, type Kept, type Sides } from "./model.ts";
import { BlockColumns } from "./BlockColumns.tsx";
import { onMac } from "../settings/defaults.ts";
import { comboLabel, editorKey } from "../settings/keys.ts";
import { OwnerButton } from "../app/owner.tsx";
import { refocusWhenGone } from "../controls/opener.ts";
import "./conflict.css";

const tookText = (side: Kept, s: Sides): string => (side === "ours" ? `Took ${s.ours}` : side === "theirs" ? `Took ${s.theirs}` : side === "both" ? "Kept both" : "Kept the original");

export interface ResolverProps {
  /** The buffer that holds the text. */
  bufferKey: string;
  path: string;
  text: string;
  /** What the banner says first, as "a.go changed on both sides." */
  lead: string;
  /** What finishes, once no markers are left: as "Apply resolves the file." */
  finish: string;
  /** The button that finishes, and those that take a side whole, if any. */
  apply: ComponentChildren;
  whole?: ComponentChildren;
  failed?: ComponentChildren;
  narrow: boolean;
  /** The sides' names; without them, what the markers name, or yours and theirs. */
  sides?: Sides | undefined;
}

export function Resolver(p: ResolverProps) {
  const app = useApp();
  const why = app.whyReadOnly;
  const [at, setAt] = useState(0);
  // Counts the asks to put the caret on block at.
  const [go, setGo] = useState(0);
  // What a screen reader is told: a side taken, or the conflict moved to. The
  // banner is quiet, so that each is said once.
  const [said, setSaid] = useState("");
  const root = useRef<HTMLDivElement>(null);
  // Read once a text, not once a render: a large file can hold many blocks.
  const found = useMemo(() => hunks(p.text), [p.text]);
  const n = Math.min(at, Math.max(0, found.length - 1));
  const hunk = found[n];
  const unsure = hunk?.ambiguous ? "A line of ======= makes the sides unclear: edit the result by hand" : undefined;

  const takeIn = (block: number, side: Kept) => {
    const now = app.buffers.get(p.bufferKey)!.text;
    const h = hunks(now)[block];
    if (!h) return;
    const next = keep(now, h, side);
    app.buffers.replace(p.bufferKey, next);
    const left = hunks(next).length;
    // The last one taken, its buttons go: the focus goes on to Apply.
    const from = document.activeElement;
    if (!left && from && root.current?.contains(from)) refocusWhenGone(from, () => root.current?.querySelector<HTMLElement>(".conflict-bar button"));
    setSaid(`${tookText(side, sides)} for conflict ${block + 1}. ${left ? `${plural(left, "conflict")} left.` : `No conflicts are left: ${p.finish}`}`);
  };
  const moveTo = (block: number) => {
    if (block !== n) setSaid(`Conflict ${block + 1} of ${found.length}.`);
    setAt(block);
  };
  const show = (block: number) => {
    moveTo(block);
    setGo((g) => g + 1);
  };
  const sides: Sides = p.sides ?? { ours: found[0]?.oursName ? sideName(found[0], "ours") : "yours", theirs: found[0]?.theirsName ? sideName(found[0], "theirs") : "theirs" };
  const names: [string, string] = [sides.ours, sides.theirs];

  if (p.narrow) {
    return (
      <div class="file-tab conflict-phone" ref={root}>
        <Banner tone="error" title="Merge conflict" quiet>
          <span>
            {p.lead} {found.length ? `${plural(found.length, "conflict")} left.` : "No markers are left."}
          </span>
          {sides.note && <span class="muted">{sides.note}</span>}
          {p.whole}
        </Banner>
        {p.failed}
        {found.map((h, i) =>
          h.ambiguous ? (
            <Placeholder key={i}>Conflict {i + 1}: a line of ======= makes the sides unclear. Resolve it on a larger screen.</Placeholder>
          ) : (
            <Fragment key={i}>
              <BlockColumns hunk={h} n={i} take={(side) => takeIn(i, side)} why={why} sides={sides} />
              {h.base === undefined && (
                <OwnerButton small label={`Keep both for conflict ${i + 1}`} onClick={() => takeIn(i, "both")}>
                  Keep both
                </OwnerButton>
              )}
            </Fragment>
          ),
        )}
        <Announce text={said} />
        <div class="conflict-bar">
          <span class="grow muted">To edit the result by hand, resolve it on a larger screen.</span>
          {p.apply}
        </div>
      </div>
    );
  }

  return (
    <div class="file-tab merge-editor" ref={root}>
      <Banner tone="error" title="Merge conflict" quiet>
        <span>
          {p.lead}
          {hunk ? ` Conflict ${n + 1} of ${found.length}.` : " No markers are left."}
          {sides.note && ` ${sides.note}`}
        </span>
        {found.length > 1 && (
          <>
            <Button small label="Previous conflict" shortcut={comboLabel(editorKey("previousConflict"), onMac())} onClick={() => show(n === 0 ? found.length - 1 : n - 1)}>
              Previous
            </Button>
            <Button small label="Next conflict" shortcut={comboLabel(editorKey("nextConflict"), onMac())} onClick={() => show(n === found.length - 1 ? 0 : n + 1)}>
              Next
            </Button>
          </>
        )}
        {/* The keyboard's way to the gutter's buttons; with the original shown, its columns have them. */}
        {hunk && hunk.base === undefined && (
          <>
            <OwnerButton small label={`Take ${sides.ours} for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "ours")}>
              Take {sides.ours}
            </OwnerButton>
            <OwnerButton small label={`Keep both for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "both")}>
              Keep both
            </OwnerButton>
            <OwnerButton small label={`Take ${sides.theirs} for conflict ${n + 1}`} disabledReason={unsure} onClick={() => takeIn(n, "theirs")}>
              Take {sides.theirs}
            </OwnerButton>
          </>
        )}
        {p.whole}
      </Banner>
      {p.failed}
      {hunk?.base !== undefined && <BlockColumns hunk={hunk} n={n} take={(side) => takeIn(n, side)} why={why ?? unsure} sides={sides} />}
      <MergeEditor
        key={p.bufferKey}
        path={p.path}
        text={p.text}
        names={names}
        current={n}
        go={go}
        readOnly={app.readOnly}
        onChange={(t) => app.buffers.edit(p.bufferKey, t)}
        onTake={(block, side) => takeIn(block, side)}
        onCurrent={moveTo}
      />
      <Announce text={said} />
      <div class="conflict-bar">
        <span class="grow muted">{hunk ? `The gutter beside each conflict takes ${sides.ours} (»), both (+) or ${sides.theirs} («).` : `No conflict markers are left. ${p.finish}`}</span>
        {p.apply}
      </div>
    </div>
  );
}
