/**
 * @file fields.tsx
 * @description Form pieces for the screens that edit things (compose, the container form, dialogs): a labelled text input in the paper style, and a labelled select. Real labels, an error and a help line read out with the control (aria-describedby).
 * Used by: the New app page, the container form, the app dialogs.
 */
import { useId, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react';

export const INPUT_CLASS =
  'h-9 w-full min-w-0 rounded-[var(--radius-tree)] border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13.5px] text-[var(--ink)] placeholder:text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:opacity-60 aria-[invalid=true]:border-[var(--hue-red-ink)]';

interface FieldShell {
  label: string;
  help?: ReactNode;
  error?: string | null;
}

function Shell({ label, help, error, id, children }: FieldShell & { id: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <label htmlFor={id} className="text-[12.5px] font-medium text-[var(--ink-2)]">
        {label}
      </label>
      {children}
      {error ? (
        <p id={`${id}-error`} className="text-[12.5px] font-medium" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}
      {help ? (
        <p id={`${id}-help`} className="text-[12.5px] text-[var(--ink-2)]">
          {help}
        </p>
      ) : null}
    </div>
  );
}

function describedBy(id: string, { help, error }: FieldShell): string | undefined {
  return [error ? `${id}-error` : '', help ? `${id}-help` : ''].filter(Boolean).join(' ') || undefined;
}

export function TextField({ label, help, error, className = '', ...input }: FieldShell & InputHTMLAttributes<HTMLInputElement>) {
  const id = useId();
  return (
    <Shell id={id} label={label} help={help} error={error}>
      <input id={id} className={`${INPUT_CLASS} ${className}`} aria-invalid={error ? true : undefined} aria-describedby={describedBy(id, { label, help, error })} {...input} />
    </Shell>
  );
}

export function SelectField({ label, help, error, children, className = '', ...select }: FieldShell & SelectHTMLAttributes<HTMLSelectElement>) {
  const id = useId();
  return (
    <Shell id={id} label={label} help={help} error={error}>
      <select id={id} className={`${INPUT_CLASS} ${className}`} aria-invalid={error ? true : undefined} aria-describedby={describedBy(id, { label, help, error })} {...select}>
        {children}
      </select>
    </Shell>
  );
}
