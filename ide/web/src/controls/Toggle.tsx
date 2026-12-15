import { useId } from "preact/hooks";

interface Props {
  label: string;
  checked: boolean;
  disabled?: boolean;
  /** Why it cannot be changed. Setting it disables it; it still shows its state. */
  disabledReason?: string | undefined;
  onChange?: (checked: boolean) => void;
}

/**
 * The box's state when it cannot be changed. One with a reason, or saving,
 * stays in the Tab order, marked aria-disabled, so the keyboard reaches it and
 * a screen reader reads why; a click or Space on it changes nothing. One
 * disabled with no reason is plainly disabled.
 */
function useOff(p: Props, saving = false) {
  const why = useId();
  const off = p.disabledReason !== undefined || saving;
  return {
    off,
    input: {
      disabled: p.disabled,
      "aria-disabled": off ? ("true" as const) : undefined,
      onClick: (e: Event) => off && e.preventDefault(),
      onChange: (e: Event) => !off && p.onChange?.((e.currentTarget as HTMLInputElement).checked),
    },
    why: p.disabledReason !== undefined ? why : undefined,
    reason: p.disabledReason !== undefined && (
      <span id={why} hidden>
        {p.disabledReason}
      </span>
    ),
  };
}

/** A setting that applies at once. Set saving until the change is stored. */
/** hint, when set, is a line under it on what it does, read as its description. */
export function Switch(p: Props & { saving?: boolean; hideLabel?: boolean; hint?: string }) {
  const id = useId();
  const o = useOff(p, p.saving);
  const box = (
    <>
      <label class={o.off ? "switch is-off" : "switch"} title={p.disabledReason}>
        <input type="checkbox" role="switch" checked={p.checked} aria-describedby={[o.why, p.hint ? id : undefined].filter(Boolean).join(" ") || undefined} {...o.input} />
        <span class={p.hideLabel ? "sr" : undefined}>{p.saving ? "Saving..." : p.label}</span>
      </label>
      {o.reason}
    </>
  );
  if (!p.hint) return box;
  return (
    <div class="switch-field">
      {box}
      <span class="muted hint" id={id}>
        {p.hint}
      </span>
    </div>
  );
}

/** name, when set, is what the box is called in place of its label, as one of many alike: "a.ts viewed". */
export function Checkbox(p: Props & { hideLabel?: boolean; name?: string }) {
  const o = useOff(p);
  return (
    <>
      <label class={o.off ? "check is-off" : "check"} title={p.disabledReason}>
        <input type="checkbox" checked={p.checked} aria-label={p.name} aria-describedby={o.why} {...o.input} />
        <span class={p.hideLabel ? "sr" : undefined}>{p.label}</span>
      </label>
      {o.reason}
    </>
  );
}

export function Segmented<T extends string>(p: {
  label: string;
  options: { value: T; label: string }[];
  value: T;
  disabled?: boolean;
  onChange?: (value: T) => void;
}) {
  return (
    <div class="seg" role="group" aria-label={p.label}>
      {p.options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === p.value}
          disabled={p.disabled}
          onClick={() => p.onChange?.(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}
