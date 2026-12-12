import { useId } from "preact/hooks";

interface Props {
  label: string;
  checked: boolean;
  disabled?: boolean;
  /** Why it cannot be changed. Setting it disables it; it still shows its state. */
  disabledReason?: string | undefined;
  onChange?: (checked: boolean) => void;
}

const change = (p: Props) => (e: Event) => p.onChange?.((e.currentTarget as HTMLInputElement).checked);

/** A setting that applies at once. Set saving until the change is stored. */
/** hint, when set, is a line under it on what it does, read as its description. */
export function Switch(p: Props & { saving?: boolean; hideLabel?: boolean; hint?: string }) {
  const id = useId();
  const box = (
    <label class="switch" title={p.disabledReason}>
      <input
        type="checkbox"
        role="switch"
        checked={p.checked}
        disabled={p.disabled || p.disabledReason !== undefined || p.saving}
        aria-describedby={p.hint ? id : undefined}
        onChange={change(p)}
      />
      <span class={p.hideLabel ? "sr" : undefined}>{p.saving ? "Saving..." : p.label}</span>
    </label>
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
  return (
    <label class="check" title={p.disabledReason}>
      <input type="checkbox" checked={p.checked} disabled={p.disabled || p.disabledReason !== undefined} aria-label={p.name} onChange={change(p)} />
      <span class={p.hideLabel ? "sr" : undefined}>{p.label}</span>
    </label>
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
