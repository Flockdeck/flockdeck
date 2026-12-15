// The Scratches list at the foot of Files: the project's scratch files, to
// open, make, rename and delete. Only an Owner has them.
import { useEffect, useRef, useState } from "preact/hooks";
import { Button, TreeNote, TreeRow } from "../controls/index.ts";
import { useMenu, type MenuItem } from "../app/bits.tsx";
import { arrowFocus, treeKey } from "../app/arrows.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { typeTag } from "../files/ops.ts";
import { askRenameFile, unsavedUnder } from "../files/move.ts";
import { visible } from "../app/text.ts";
import { ScratchCheckout } from "./model.ts";

/**
 * The list's rows answer the tree's keys. Up from its heading goes to the
 * tree's last file, which only the tree can draw; other moves go by the page.
 */
export function Scratches(p: { up: () => void }) {
  const app = useApp();
  const { projectId, conn, treeTick } = useAppPick("projectId", "conn", "treeTick");
  const asked = useSelect(app.store, (s) => s.selectInFiles);
  const [open, setOpen] = useState(false);
  const [names, setNames] = useState<string[]>();
  const [failed, setFailed] = useState(false);
  // The command box offers the menu of the scratch file in hand.
  const menu = useMenu();
  const rows = useRef<HTMLDivElement>(null);
  const owner = conn.status === "connected" && conn.hello.role === "owner";
  const place = { projectId: projectId ?? "", checkout: ScratchCheckout };

  const load = () => {
    if (!projectId || !owner) return;
    app.transport.call("files.tree", { ...place, path: "" }).then(
      (r) => {
        setFailed(false);
        setNames(r.entries.filter((e) => e.kind === "file").map((e) => e.name).sort((a, b) => a.localeCompare(b)));
      },
      () => setFailed(true),
    );
  };
  useEffect(load, [projectId, owner, treeTick]);
  // Opened again after a failed read, it reads again.
  useEffect(() => {
    if (open && failed) load();
  }, [open]);

  // Select in Files on a scratch file opens the list at its row.
  const selecting = useRef<string>(undefined);
  useEffect(() => {
    if (!asked?.scratch) return;
    selecting.current = asked.path;
    setOpen(true);
  }, [asked?.n]);
  useEffect(() => {
    const name = selecting.current;
    if (!name || !open || !names?.includes(name)) return;
    selecting.current = undefined;
    rows.current?.querySelector<HTMLElement>(`[data-scratch="${CSS.escape(name)}"] [role=treeitem]`)?.focus();
  });

  if (!projectId || !owner) return null;

  const openFile = (name: string) => app.open({ kind: "file", path: name, checkout: ScratchCheckout });
  const remove = (name: string) => {
    const held = unsavedUnder(app, ScratchCheckout, name).length > 0;
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${visible(name)}?`,
        text: "The scratch file is deleted from the machine." + (held ? " Its unsaved changes are lost." : ""),
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: async () => {
          await app.transport.call("files.delete", { ...place, path: name });
          app.pathMoved(ScratchCheckout, name);
          load();
        },
      },
    });
  };
  const rename = (name: string) => askRenameFile(app, place, name, load);
  const fileItems = (name: string): MenuItem[] => [
    { label: "Open", run: () => openFile(name) },
    { label: "Rename...", hint: "F2", owner: true, run: () => rename(name) },
    { label: "Delete...", hint: "Delete", owner: true, danger: true, run: () => remove(name) },
  ];
  const keyDown = (e: KeyboardEvent, name?: string) => {
    if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
    const move = treeKey(e.key, { dir: name === undefined, expanded: open });
    if (!move) return;
    const row = e.currentTarget as HTMLElement;
    const all = [...(row.closest(".tool-body")?.querySelectorAll<HTMLElement>(".tree-row") ?? [])];
    e.preventDefault();
    if (move === "previous" && name === undefined) p.up();
    else if (move === "next" || move === "previous") arrowFocus(move === "next" ? "ArrowDown" : "ArrowUp", all, row);
    else if (move === "first") all[0]?.focus();
    else if (move === "last") all.at(-1)?.focus();
    else if (move === "expand" || move === "collapse") setOpen(move === "expand");
    else if (name === undefined) return;
    else if (move === "parent") rows.current?.querySelector<HTMLElement>(".tree-row")?.focus();
    else if (move === "rename") rename(name);
    else remove(name);
  };
  const listItems: MenuItem[] = [{ label: "New scratch file...", owner: true, run: () => app.newScratch() }];
  menu.offer(() => {
    const name = names?.find((n) => n === menu.inHand());
    return name ? { what: name, items: fileItems(name) } : { what: "Scratches", items: listItems };
  });

  return (
    <div role="none" ref={rows} onFocusIn={menu.hold} onContextMenu={(e) => menu.open(e, listItems)}>
      <TreeRow depth={0} expanded={open} onClick={() => setOpen(!open)} onKeyDown={(e) => keyDown(e)}>
        <span class="twist" aria-hidden="true">
          {open ? "▾" : "▸"}
        </span>
        <span class="tree-name">Scratches</span>
      </TreeRow>
      {open && failed && !names && <TreeNote depth={1}>The scratch files could not be read. Close Scratches and open it to try again.</TreeNote>}
      {open && !failed && !names && <TreeNote depth={1}>Loading...</TreeNote>}
      {open && names?.length === 0 && (
        <TreeNote depth={1}>
          <Button small variant="link" onClick={() => app.newScratch()}>
            New scratch file...
          </Button>
        </TreeNote>
      )}
      {open &&
        names?.map((name, i) => (
          <div role="none" key={name} data-scratch={name} data-menu-key={name} onContextMenu={(e) => menu.open(e, fileItems(name))}>
            <TreeRow
              depth={1}
              place={i + 1}
              of={names.length}
              onClick={() => openFile(name)}
              onKeyDown={(e) => keyDown(e, name)}
            >
              <span class="twist" aria-hidden="true" />
              <span class="tree-type" aria-hidden="true">
                {typeTag(name)}
              </span>
              <span class="tree-name">{name}</span>
            </TreeRow>
          </div>
        ))}
      {menu.node}
    </div>
  );
}
