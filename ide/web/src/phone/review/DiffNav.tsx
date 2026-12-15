// Previous and next change and file under a diff opened on the phone, as the
// desk's Ctrl+F7 and Alt+Down go, saying where each lands.
import { useRef } from "preact/hooks";
import { Button } from "../../controls/index.ts";
import { announce } from "../../app/announce.tsx";
import { placeText } from "../../review/keys.ts";
import { visible } from "../../app/text.ts";

/** Under an open diff: its previous and next change, and the previous and next file, each saying where it landed. Hunk headers carry data-hunk. */
export function DiffNav(p: { path: string; paths: string[]; onFile: (path: string) => void }) {
  const at = useRef(0);
  const box = useRef<HTMLDivElement>(null);
  const change = (step: 1 | -1) => {
    const hunks = [...(box.current?.parentElement?.querySelectorAll<HTMLElement>(".phone-diff [data-hunk]") ?? [])];
    const n = at.current + step;
    const to = hunks[n - 1];
    announce(placeText("change", to ? n : step === 1 ? hunks.length + 1 : 0, hunks.length, visible(p.path)));
    if (!to) return;
    at.current = n;
    to.focus();
    to.scrollIntoView?.({ block: "center" });
  };
  const file = (step: 1 | -1) => {
    const i = p.paths.indexOf(p.path) + step;
    const next = p.paths[i];
    announce(placeText("file", next ? i + 1 : step === 1 ? p.paths.length + 1 : 0, p.paths.length, visible(next ?? "")));
    if (next) p.onFile(next);
  };
  return (
    <div class="phone-diff-nav" ref={box}>
      <Button onClick={() => change(-1)}>Previous change</Button>
      <Button onClick={() => change(1)}>Next change</Button>
      <Button onClick={() => file(-1)}>Previous file</Button>
      <Button onClick={() => file(1)}>Next file</Button>
    </div>
  );
}
