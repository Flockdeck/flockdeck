// The file mask field of a text search, the same in the search box and on
// the phone: it reads and keeps the project's mask.
import { useId } from "preact/hooks";
import { maskExample } from "./mask.ts";

export function MaskField(p: { mask: string; onMask: (mask: string) => void; class: string }) {
  const hint = useId();
  return (
    <>
      <input
        class={p.class}
        aria-label="File mask"
        aria-describedby={hint}
        title="Files to search, such as *.go. ! leaves files out."
        placeholder={`File mask: ${maskExample}`}
        autocapitalize="off"
        value={p.mask}
        onInput={(e) => p.onMask(e.currentTarget.value)}
      />
      {/* The title shows only on hover; this is read out with the field. */}
      <span class="sr" id={hint}>
        Such as {maskExample}. ! leaves files out.
      </span>
    </>
  );
}
