// The usage chip. Its popover loads the first time it opens.
import { useRef, useState } from "preact/hooks";
import { Chip } from "../controls/index.ts";
import { useAppPick } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";
import { chipText, spent } from "./model.ts";
import "./usage.css";

const Popover = lazy(() => import("./UsagePopover.tsx").then((m) => m.Popover));

export function UsageButton() {
  const { usage, width } = useAppPick("usage", "width");
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLSpanElement>(null);
  return (
    <span class="usage" ref={wrap}>
      <Chip expanded={open} onClick={() => setOpen(!open)}>
        {width === "wide" || width === "full" ? [chipText(usage, false), spent(usage)].filter(Boolean).join(" · ") : chipText(usage, true)}
      </Chip>
      {open && <Popover close={() => setOpen(false)} back={() => wrap.current?.querySelector<HTMLElement>(".chip")?.focus()} />}
    </span>
  );
}
