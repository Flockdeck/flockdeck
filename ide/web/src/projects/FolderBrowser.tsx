// The host's folders, one level at a time from home, for a device with no
// folder dialog of its own: a browser, a remote window or the phone.
import { useState } from "preact/hooks";
import type { BrowseResult } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { visible } from "../app/text.ts";
import { Button, Dialog, ErrorText } from "../controls/index.ts";

export function FolderBrowser(p: { onChoose: (path: string) => void; onCancel: () => void }) {
  const app = useApp();
  // Empty is the home folder.
  const [at, setAt] = useState("");
  const shown = useLoad<BrowseResult>(() => app.transport.call("files.browse", { path: at }), [at]);
  const here = shown.value;
  const go = (path: string) => setAt(path);
  return (
    <Dialog
      title="Choose a folder"
      onCancel={p.onCancel}
      actions={
        <>
          <Button variant="primary" disabledReason={here ? undefined : "Waiting for the folder list"} onClick={() => here && p.onChoose(here.path)}>
            Choose this folder
          </Button>
          <Button onClick={p.onCancel}>Cancel</Button>
        </>
      }
    >
      <p class="folder-at">
        <code>{here ? visible(here.path) : visible(at) || "Home folder"}</code>
      </p>
      <p class="muted">Click a folder to go into it, then press Choose this folder to open the one shown.</p>
      {shown.error && <ErrorText>{shown.error}</ErrorText>}
      {shown.error && at && <Button onClick={() => go("")}>Go to the home folder</Button>}
      {here && (
        <ul class="folder-list" aria-label={`Folders in ${visible(here.path)}`}>
          {here.parent && (
            <li>
              <Button variant="link" label="Up to the folder above" onClick={() => go(here.parent!)}>
                ..
              </Button>
            </li>
          )}
          {here.folders.map((name) => (
            <li key={name}>
              <Button variant="link" onClick={() => go(joinFolder(here.path, name))}>
                {visible(name)}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {here && here.folders.length === 0 && <p class="muted">No folders in here.</p>}
      {here?.truncated && <p class="muted">Only the first {here.folders.length} folders are listed. Type the path to reach one further down.</p>}
    </Dialog>
  );
}

/** A folder inside path, with the host's own separator. */
export function joinFolder(path: string, name: string): string {
  const sep = /^[A-Za-z]:\\|^\\\\/.test(path) ? "\\" : "/";
  return path.endsWith(sep) ? path + name : path + sep + name;
}
