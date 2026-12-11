// The file tree and its menu (new file, new folder, rename, delete). Folders
// are read when they are opened and again when files change.
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Change, Entry } from "../../../proto/ts/proto.ts";
import { Button, Placeholder, TreeRow, ErrorText } from "../controls/index.ts";
import { Loading, ToolHeader, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { fileHistoryItems } from "../gitlog/model.ts";
import { useApp } from "../app/ctx.ts";
import { tabId } from "../app/layout.ts";
import { useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import type { Buffer } from "./buffers.ts";
import { changeWord } from "../changes/diff.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { download, saveToBrowser } from "./download.ts";
import { isDirty } from "./buffers.ts";
import { baseOf, dirOf, join, nameError, renamedIn, treeKey, within } from "./ops.ts";
import { arrowFocus } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { plural } from "../app/text.ts";

// The two letter tag of a script file.
const tag = (name: string) => (/\.[cm]?tsx?$/.test(name) ? "TS" : /\.([cm]?jsx?|json)$/.test(name) ? "JS" : "");

type Edit = { kind: "file" | "dir"; dir: string } | { kind: "rename"; path: string };

function NameRow(p: { depth: number; initial: string; siblings: string[]; onDone: (name?: string) => Promise<string | undefined> }) {
  const [name, setName] = useState(p.initial);
  const [error, setError] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.select(), []);
  const submit = async () => {
    if (name === p.initial) return void p.onDone();
    setError(nameError(name, p.siblings) ?? (await p.onDone(name)));
  };
  return (
    <div class="tree-edit" style={{ paddingLeft: `${10 + 12 * p.depth}px` }}>
      <input
        ref={input}
        class="input"
        aria-label="Name"
        aria-invalid={error ? true : undefined}
        value={name}
        onInput={(e) => setName(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") void submit();
          else if (e.key === "Escape") void p.onDone();
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
        onBlur={() => !error && void p.onDone()}
      />
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </div>
  );
}

export function FileTree() {
  const app = useApp();
  // Only what the tree shows: a caret move or a keystroke elsewhere does not
  // draw thousands of rows again.
  const { projectId, checkout, treeTick, status, projects = [] } = useSelect(app.store, (s) => ({
    projectId: s.projectId,
    checkout: s.checkout,
    treeTick: s.treeTick,
    status: s.status,
    projects: s.projects,
  }));
  const unsaved = useSelect(app.buffers.store, (b) => unsavedIn(b.all, projectId, checkout));
  const [open, setOpen] = useState<Set<string>>(new Set([""]));
  const [dirs, setDirs] = useState<Record<string, Entry[] | { error: string }>>({});
  const [truncated, setTruncated] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<string>();
  const [edit, setEdit] = useState<Edit>();
  const menu = useMenu();
  // Away from the machine a file can be taken as a download.
  const remote = useContext(RemoteContext);
  const project = app.project;
  const root = `${projectId}\n${checkout}`;

  const shown = useRef<string | undefined>(undefined);
  const tree = useRef<HTMLDivElement>(null);
  useRoving(tree, ".tree-row");
  const load = (dir: string) => {
    if (!projectId) return;
    app.transport.call("files.tree", { projectId, checkout, path: dir }).then(
      (r) => {
        if (shown.current !== root) return;
        setDirs((d) => ({ ...d, [dir]: r.entries }));
        setTruncated((t) => {
          const next = new Set(t);
          if (r.truncated) next.add(dir);
          else next.delete(dir);
          return next;
        });
      },
      (e: Error) => shown.current === root && setDirs((d) => ({ ...d, [dir]: { error: e.message } })),
    );
  };
  useEffect(() => {
    if (shown.current === root) return open.forEach(load);
    shown.current = root;
    setDirs({});
    setOpen(new Set([""]));
    setTruncated(new Set());
    setEdit(undefined);
    load("");
  }, [root, treeTick]);

  if (!project) return <ToolHeader title="Files" />;

  const changes = typeof status === "object" ? status.changes : [];
  const marks = new Map<string, Change>(changes.map((c) => [c.path, c]));

  const toggle = (dir: string) => {
    const next = new Set(open);
    if (next.delete(dir)) setOpen(next);
    else {
      setOpen(next.add(dir));
      load(dir);
    }
  };

  const siblings = (dir: string) => {
    const e = dirs[dir];
    return Array.isArray(e) ? e.map((x) => x.name) : [];
  };

  const unsavedUnder = (path: string) => app.buffers.dirty().filter((b) => b.ref.checkout === checkout && within(b.ref.path, path));

  const done = async (name?: string): Promise<string | undefined> => {
    if (!edit || name === undefined) {
      setEdit(undefined);
      return undefined;
    }
    const base = { projectId: project.id, checkout };
    try {
      if (edit.kind === "rename") {
        if (unsavedUnder(edit.path).length > 0) return "Save the unsaved changes first";
        const to = join(dirOf(edit.path), name);
        await app.transport.call("files.rename", { ...base, path: edit.path, to });
        app.pathMoved(checkout, edit.path, to);
        setOpen((o) => renamedIn(o, edit.path, to));
        load(dirOf(edit.path));
      } else {
        const path = join(edit.dir, name);
        await app.transport.call("files.create", { ...base, path, kind: edit.kind });
        load(edit.dir);
        if (edit.kind === "file") app.openFile(path);
      }
      setEdit(undefined);
      return undefined;
    } catch (err) {
      return (err as Error).message;
    }
  };

  const remove = (path: string, isDir: boolean) => {
    const held = unsavedUnder(path).length;
    const inside = dirs[path];
    const folder = Array.isArray(inside) ? `The folder and the ${plural(inside.length, "item")} in it are` : "The folder and everything in it is";
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${path}?`,
        text:
          (isDir ? `${folder} deleted from this computer.` : "The file is deleted from this computer.") +
          " git can restore it only if it was committed." +
          (held ? " Its unsaved changes are lost." : ""),
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: async () => {
          await app.transport.call("files.delete", { projectId: project.id, checkout, path });
          app.pathMoved(checkout, path);
          load(dirOf(path));
        },
      },
    });
  };

  const create = (kind: "file" | "dir", dir: string) => {
    if (!open.has(dir)) toggle(dir);
    setEdit({ kind, dir });
  };

  // Arrows move between rows, Right and Left open and close folders, F2 renames, Delete deletes.
  const keyDown = (e: KeyboardEvent, path: string, entry: Entry | undefined) => {
    const dir = !entry || entry.kind === "dir";
    const move = treeKey(e.key, { dir, expanded: open.has(path) });
    if (!move) return;
    const row = e.currentTarget as HTMLElement;
    const rows = [...(row.closest(".tool-body")?.querySelectorAll<HTMLElement>(".tree-row") ?? [])];
    e.preventDefault();
    if (move === "next" || move === "previous") arrowFocus(move === "next" ? "ArrowDown" : "ArrowUp", rows, row);
    else if (move === "first") rows[0]?.focus();
    else if (move === "last") rows.at(-1)?.focus();
    else if (move === "expand" || move === "collapse") toggle(path);
    else if (move === "parent") {
      if (entry) rows.find((r) => r.dataset.path === dirOf(path))?.focus();
    } else if (!entry || app.readOnly) return;
    else if (move === "rename") setEdit({ kind: "rename", path });
    else remove(path, entry.kind === "dir");
  };

  const items = (path: string, entry: Entry | undefined): MenuItem[] => {
    const dir = !entry ? "" : entry.kind === "dir" ? path : dirOf(path);
    const disabled = app.readOnly;
    return [
      ...(entry && entry.kind !== "dir"
        ? [
            { label: "Open", run: () => app.openFile(path) },
            {
              label: "Open to the right",
              run: () => {
                app.openFile(path);
                app.split(tabId({ kind: "file", path, checkout }));
              },
            },
          ]
        : []),
      { label: "New file...", run: () => create("file", dir), disabled, separated: !!entry && entry.kind !== "dir" },
      { label: "New folder...", run: () => create("dir", dir), disabled },
      ...(entry
        ? [
            { label: "Rename...", run: () => setEdit({ kind: "rename", path }), disabled },
            { label: "Delete...", run: () => remove(path, entry.kind === "dir"), disabled, danger: true },
            copyItem("Copy path", path, (t) => app.say(t)),
          ]
        : []),
      ...(entry && entry.kind !== "dir"
        ? fileHistoryItems((t) => app.open(t), checkout, path)
        : [{ label: "Show history for this folder", run: () => app.open({ kind: "folderHistory", path: dir, checkout }) }]),
      ...(!remote && entry
        ? [{ label: "Reveal in folder", disabled, run: () => void app.attempt(() => app.transport.call("files.reveal", { projectId: project!.id, checkout, path })) }]
        : []),
      ...(remote && entry && entry.kind !== "dir"
        ? [
            {
              label: "Download",
              disabled,
              run: () =>
                void app.attempt(async () => saveToBrowser(baseOf(path), await download(app.transport, { projectId: project!.id, checkout, path }))),
            },
          ]
        : []),
    ];
  };

  // The rows' handlers, one object across redraws, so that a row whose own
  // props are the same is not drawn again.
  const on = useRef<LineHandlers>({} as LineHandlers);
  on.current = {
    keyDown,
    menu: (e, path, entry) => menu.open(e, items(path, entry)),
    choose: (path, isDir) => {
      setSelected(path);
      if (isDir) toggle(path);
      else app.openFile(path);
    },
  };

  const rows = (dir: string, depth: number): ComponentChildren => {
    const entries = dirs[dir];
    if (!entries) return <Loading text="Loading files..." />;
    if (!Array.isArray(entries)) return <Placeholder>{entries.error}</Placeholder>;
    return (
      <>
        {edit && edit.kind !== "rename" && edit.dir === dir && <NameRow depth={depth} initial="" siblings={siblings(dir)} onDone={done} />}
        {entries.map((entry) => {
          const path = join(dir, entry.name);
          const isDir = entry.kind === "dir" || entry.target === "dir";
          const expanded = isDir && open.has(path);
          const mark = marks.get(path);
          if (edit?.kind === "rename" && edit.path === path) {
            return <NameRow key={path} depth={depth} initial={baseOf(path)} siblings={siblings(dir)} onDone={done} />;
          }
          return (
            <div key={path} role="none">
              <FileLine
                path={path}
                entry={entry}
                depth={depth}
                isDir={isDir}
                expanded={expanded}
                selected={selected === path}
                mark={mark ? changeWord(mark) : undefined}
                conflict={!!mark?.conflict}
                unsaved={unsaved.includes(path)}
                on={on}
              />
              {expanded && rows(path, depth + 1)}
            </div>
          );
        })}
        {truncated.has(dir) && <Placeholder>Not all of this folder is shown.</Placeholder>}
      </>
    );
  };

  return (
    <>
      <ToolHeader title="Files">
        <Button small variant="link" onClick={() => app.open({ kind: "projects" })}>
          Projects
        </Button>
      </ToolHeader>
      <div class="tool-body" role="tree" aria-label="Files" ref={tree} onContextMenu={(e) => menu.open(e, items("", undefined))}>
        <TreeRow depth={0} expanded={open.has("")} path="" onKeyDown={(e) => keyDown(e, "", undefined)} onClick={() => toggle("")}>
          <span class="twist" aria-hidden="true">
            {open.has("") ? "▾" : "▸"}
          </span>
          <span class="tree-name">{project.name}</span>
        </TreeRow>
        {open.has("") && rows("", 1)}
        {projects
          .filter((p) => p.id !== project.id)
          .map((p) => (
            <TreeRow key={p.id} depth={0} expanded={false} onClick={() => app.switchProject(p.id)}>
              <span class="twist" aria-hidden="true">
                ▸
              </span>
              <span class="tree-name">{p.name}</span>
            </TreeRow>
          ))}
      </div>
      {menu.node}
    </>
  );
}

/** The checkout's files with unsaved edits, sorted, so that the same list is equal. */
function unsavedIn(all: Record<string, Buffer>, projectId: string | undefined, checkout: string): string[] {
  return Object.values(all)
    .filter((b) => b.ref.projectId === projectId && b.ref.checkout === checkout && isDirty(b))
    .map((b) => b.ref.path)
    .sort();
}

interface LineHandlers {
  keyDown(e: KeyboardEvent, path: string, entry: Entry | undefined): void;
  menu(e: MouseEvent, path: string, entry: Entry): void;
  choose(path: string, isDir: boolean): void;
}

/** A file or folder's row. Drawn again only when its own props change. */
const FileLine = memo(function FileLine(p: {
  path: string;
  entry: Entry;
  depth: number;
  isDir: boolean;
  expanded: boolean;
  selected: boolean;
  mark: string | undefined;
  conflict: boolean;
  unsaved: boolean;
  on: { current: LineHandlers };
}) {
  return (
    <div role="none" onContextMenu={(e) => p.on.current.menu(e, p.path, p.entry)}>
      <TreeRow
        depth={p.depth}
        selected={p.selected}
        expanded={p.isDir ? p.expanded : undefined}
        path={p.path}
        onKeyDown={(e) => p.on.current.keyDown(e, p.path, p.entry)}
        onClick={() => p.on.current.choose(p.path, p.isDir)}
      >
        <span class="twist" aria-hidden="true">
          {p.isDir ? (p.expanded ? "▾" : "▸") : ""}
        </span>
        {!p.isDir && (
          <span class="tree-type" aria-hidden="true">
            {tag(p.entry.name)}
          </span>
        )}
        <span class={p.mark ? "tree-name changed" : "tree-name"}>
          {p.entry.name}
          {p.unsaved ? " •" : ""}
        </span>
        {p.mark && <span class={p.conflict ? "tree-mark conflict" : "tree-mark"}>{p.mark}</span>}
      </TreeRow>
    </div>
  );
});
