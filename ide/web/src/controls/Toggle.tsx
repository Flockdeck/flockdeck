import { useId } from "preact/hooks";

interface Props {
  label: string;
  checked: boolean;
  disabled?: boolean;
  /** Why it cannot be changed. Setting it disables it; it still shows its state. */
  disabledReason?: string | undefined;
  onChange?: (checked: boolean) => void;
}

type BoxProps = Props & { hideLabel?: boolean; saving?: boolean; name?: string; hint?: string };

/**
 * A switch or checkbox. One that cannot be changed for a reason, or while it
 * saves, stays in the Tab order, marked aria-disabled, so the keyboard reaches
 * it and a screen reader reads why; a click or Space on it changes nothing.
 * One disabled with no reason is plainly disabled. hintId: what describes it too.
 */
function Box(p: BoxProps & { kind: "switch" | "check"; hintId?: string }) {
  const id = useId();
  const why = p.disabledReason && id;
  const off = !!why || p.saving;
  return (
    <>
      <label class={p.kind} title={p.disabledReason}>
        <input
          type="checkbox"
          role={p.kind === "switch" ? "switch" : undefined}
          checked={p.checked}
          disabled={p.disabled}
          aria-disabled={off || undefined}
          aria-label={p.name}
          aria-describedby={[why, p.hintId].filter(Boolean).join(" ") || undefined}
          // A prevented click is no change.
          onClick={(e) => off && e.preventDefault()}
          onChange={(e) => p.onChange?.(e.currentTarget.checked)}
        />
        <span class={p.hideLabel ? "sr" : undefined}>{p.saving ? "Saving..." : p.label}</span>
      </label>
      {why && (
        <span id={id} hidden>
          {p.disabledReason}
        </span>
      )}
    </>
  );
}

/** A setting that applies at once. Set saving until the change is stored. */
/** hint, when set, is a line under it on what it does, read as its description. */
/** byDefault: the setting's default, said after the hint, so a changed one can be put back. */
export function Switch(p: BoxProps & { byDefault?: boolean }) {
  const id = useId();
  const hint = [p.hint, p.byDefault === undefined ? "" : `${p.byDefault ? "On" : "Off"} by default.`].filter(Boolean).join(" ");
  if (!hint) return <Box {...p} kind="switch" />;
  return (
    <div class="switch-field">
      <Box {...p} kind="switch" hintId={id} />
      <span class="muted hint" id={id}>
        {hint}
      </span>
    </div>
  );
}

/** name, when set, is what the box is called in place of its label, as one of many alike: "a.ts viewed". */
export function Checkbox(p: Omit<BoxProps, "hint" | "saving">) {
  return <Box {...p} kind="check" />;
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
