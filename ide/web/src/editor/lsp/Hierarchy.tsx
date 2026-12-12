// The dock's call or type hierarchy: the function or type it was asked at,
// and under it its callers, callees, supertypes or subtypes, each opened a
// level at a time, as the language server is asked about that item's place.
import { useRef, useState } from "preact/hooks";
import { useRoving } from "../../app/roving.ts";
import { treeKeyDown } from "../../app/arrows.ts";
import type { LSPHierarchyItem } from "../../../../proto/ts/proto.ts";
import { useApp } from "../../app/ctx.ts";
import { useStore } from "../../app/store.ts";
import { visible } from "../../app/text.ts";
import { Button } from "../../controls/index.ts";
import type { Hierarchy, LSPHierarchyKind } from "./model.ts";

const titles: Record<LSPHierarchyKind, string> = { callers: "Callers", callees: "Callees", supertypes: "Supertypes", subtypes: "Subtypes" };
const pairs: Record<LSPHierarchyKind, [LSPHierarchyKind, LSPHierarchyKind]> = {
  callers: ["callers", "callees"],
  callees: ["callers", "callees"],
  supertypes: ["supertypes", "subtypes"],
  subtypes: ["supertypes", "subtypes"],
};

export function HierarchyView() {
  const app = useApp();
  const { hierarchy: h } = useStore(app.desk.lsp.store);
  if (!h) return null;
  const ref = (it: LSPHierarchyItem) => ({ projectId: h.projectId, checkout: h.checkout, path: it.location.path });
  return (
    <>
      <div class="hierarchy-head">
        <span>
          {titles[h.kind]} of <b>{visible(h.root.name)}</b>
        </span>
        {pairs[h.kind].map((k) => (
          <Button key={k} small variant={k === h.kind ? undefined : "link"} disabledReason={k === h.kind ? "Shown" : undefined} onClick={() => void app.attempt(() => app.desk.lsp.showHierarchy(ref(h.root), h.root.location.range.start, k))}>
            {titles[k]}
          </Button>
        ))}
      </div>
      <Items key={`${h.kind}:${h.root.location.path}:${h.root.location.range.start.line}`} h={h} />
    </>
  );
}

/** The items under the root: one Tab stop, the arrow keys moving, Right and Left opening and closing an item. */
function Items({ h }: { h: Hierarchy }) {
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".hierarchy-item");
  return (
    <ul class="hierarchy" aria-label={titles[h.kind]} ref={box}>
      {h.items.map((it, i) => (
        <Item key={i} item={it} h={h} />
      ))}
      {!h.items.length && <li class="muted">None found</li>}
      {h.truncated && <li class="muted">Only the first are listed.</li>}
    </ul>
  );
}

function Item({ item, h }: { item: LSPHierarchyItem; h: Hierarchy }) {
  const app = useApp();
  const [under, setUnder] = useState<LSPHierarchyItem[]>();
  const [open, setOpen] = useState(false);
  const at = item.location;
  const toggle = () => {
    if (open) return setOpen(false);
    setOpen(true);
    if (under || at.external) return;
    void app.attempt(async () => setUnder((await app.desk.lsp.hierarchyAt({ projectId: h.projectId, checkout: h.checkout, path: at.path }, at.range.start, h.kind)).items));
  };
  return (
    <li>
      <div class="hierarchy-row">
        {/* For the mouse: from the keyboard, Right and Left on the row open and close it. */}
        <button type="button" class="hierarchy-twisty" tabIndex={-1} aria-hidden="true" disabled={at.external} onClick={toggle}>
          {at.external ? "" : open ? "▾" : "▸"}
        </button>
        <button
          type="button"
          class="lsp-row hierarchy-item"
          data-key={`${at.path}:${at.range.start.line}:${at.range.start.character}`}
          aria-expanded={at.external ? undefined : open}
          aria-disabled={at.external ? "true" : undefined}
          onKeyDown={(e) => treeKeyDown(e, (e.currentTarget as HTMLElement).closest(".hierarchy"), ".hierarchy-item", { parent: !at.external, open, toggle })}
          onClick={() => !at.external && app.open({ kind: "file", path: at.path, checkout: h.checkout, line: at.range.start.line + 1, col: at.range.start.character + 1 })}
        >
          <span>{visible(item.name)}</span>
          <span class="muted">
            {visible(item.detail ? `${item.detail} · ` : "")}
            {visible(at.path)}:{at.range.start.line + 1}
          </span>
        </button>
      </div>
      {open && under && (
        <ul>
          {under.map((it, i) => (
            <Item key={i} item={it} h={h} />
          ))}
          {!under.length && <li class="muted">None found</li>}
        </ul>
      )}
    </li>
  );
}
