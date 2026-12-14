import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

interface Common {
  label: string;
  value: string;
  onInput?: (value: string) => void;
  disabled?: boolean;
  error?: string;
  /** A line under the field on what it is for, read as its description. */
  hint?: string;
}

function Labelled(p: { id: string; label: string; error?: string; hint?: string; children: ComponentChildren }) {
  return (
    <div class="field">
      <label class="field-label" for={p.id}>
        {p.label}
      </label>
      {p.children}
      {p.hint && (
        <span class="muted hint" id={p.id + "-hint"}>
          {p.hint}
        </span>
      )}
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
    "aria-describedby": [p.hint && id + "-hint", p.error !== undefined && id + "-error"].filter(Boolean).join(" ") || undefined,
    onInput: (e: Event) => p.onInput?.((e.currentTarget as HTMLInputElement).value),
  };
}

/**
 * A text field. secret hides what is typed, for a key or token; suggestions
 * are offered as it is typed, and anything else may still be typed.
 */
export function Input(p: Common & { query?: boolean; secret?: boolean; suggestions?: readonly string[] }) {
  const id = useId();
  const list = p.suggestions?.length ? id + "-list" : undefined;
  return (
    <Labelled id={id} label={p.label} error={p.error} hint={p.hint}>
      {p.secret ? (
        <input type="password" autocomplete="off" class="input" {...shared(id, p)} />
      ) : (
        <input type="text" list={list} class={p.query ? "input input-query" : "input"} {...shared(id, p)} />
      )}
      {list && (
        <datalist id={list}>
          {p.suggestions!.map((s) => (
            <option key={s} value={s} />
          ))}
        </datalist>
      )}
    </Labelled>
  );
}

export function TextArea(p: Common & { rows?: number }) {
  const id = useId();
  return (
    <Labelled id={id} label={p.label} error={p.error} hint={p.hint}>
      <textarea class="input" rows={p.rows ?? 4} {...shared(id, p)} />
    </Labelled>
  );
}

/** One choice of a Select. Choices with a group are listed under its name, in the order the groups first come. */
export interface SelectOption {
  value: string;
  label: string;
  group?: string;
}

/** The choices of a select, those of a group under its name. */
export function Options(p: { options: SelectOption[]; value: string }) {
  const option = (o: SelectOption) => (
    <option key={o.value} value={o.value} selected={o.value === p.value}>
      {o.label}
    </option>
  );
  return (
    <>
      {[...new Set(p.options.map((o) => o.group))].map((group) => {
        const list = p.options.filter((o) => o.group === group).map(option);
        return group === undefined ? list : <optgroup key={group} label={group}>{list}</optgroup>;
      })}
    </>
  );
}

export function Select(p: Common & { options: SelectOption[] }) {
  const id = useId();
  return (
    <Labelled id={id} label={p.label} error={p.error} hint={p.hint}>
      <select class="input" {...shared(id, p)}>
        <Options options={p.options} value={p.value} />
      </select>
    </Labelled>
  );
}
