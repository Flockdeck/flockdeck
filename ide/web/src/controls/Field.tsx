import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

interface Common {
  label: string;
  value: string;
  onInput?: (value: string) => void;
  disabled?: boolean;
  error?: string;
}

function Labelled(p: { id: string; label: string; error?: string; children: ComponentChildren }) {
  return (
    <div class="field">
      <label class="field-label" for={p.id}>
        {p.label}
      </label>
      {p.children}
      {p.error !== undefined && (
        <span class="field-error" id={p.id + "-error"}>
          {p.error}
        </span>
      )}
    </div>
  );
}

function shared(id: string, p: Common) {
  return {
    id,
    value: p.value,
    disabled: p.disabled,
    "aria-invalid": p.error !== undefined ? true : undefined,
    "aria-describedby": p.error !== undefined ? id + "-error" : undefined,
    onInput: (e: Event) => p.onInput?.((e.currentTarget as HTMLInputElement).value),
  };
}

export function Input(p: Common & { query?: boolean }) {
  const id = useId();
  return (
    <Labelled id={id} label={p.label} error={p.error}>
      <input type="text" class={p.query ? "input input-query" : "input"} {...shared(id, p)} />
    </Labelled>
  );
}

export function TextArea(p: Common & { rows?: number }) {
  const id = useId();
  return (
    <Labelled id={id} label={p.label} error={p.error}>
      <textarea class="input" rows={p.rows ?? 4} {...shared(id, p)} />
    </Labelled>
  );
}

export function Select(p: Common & { options: { value: string; label: string }[] }) {
  const id = useId();
  return (
    <Labelled id={id} label={p.label} error={p.error}>
      <select class="input" {...shared(id, p)}>
        {p.options.map((o) => (
          <option key={o.value} value={o.value} selected={o.value === p.value}>
            {o.label}
          </option>
        ))}
      </select>
    </Labelled>
  );
}
