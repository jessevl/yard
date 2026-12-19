/**
 * @file Field.tsx
 * @description A labelled field and a text area inside an opened settings row, drawn with Frameer's settings kit's field (`FIELD`: 36 px, 44 px with 16 px text on a phone) and its small label, with help or a problem under it (read out with the field).
 * Used by: Your account's rows, the notification settings and the other settings pages' opened rows.
 */
import { useId, type InputHTMLAttributes, type ReactNode } from 'react';
import { FIELD } from '@frameer/settings';

interface FieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange' | 'value'> {
  label: string;
  help?: ReactNode;
  error?: string | null;
  value: string;
  onChange: (value: string) => void;
}

export function Field({ label, help, error, value, onChange, className = '', ...input }: FieldProps) {
  const id = useId();
  return (
    <div className={`flex min-w-0 flex-col gap-1.5 ${className}`}>
      <label htmlFor={id} className="text-[12.5px] font-medium text-[var(--ink-2)]">
        {label}
      </label>
      <input id={id} value={value} onChange={(event) => onChange(event.target.value)} aria-invalid={error ? true : undefined} aria-describedby={error || help ? `${id}-note` : undefined} className={error ? `${FIELD} shadow-[0_0_0_1px_var(--hue-red-ink)]` : FIELD} {...input} />
      {error ? (
        <p id={`${id}-note`} role="alert" className="text-[12px] text-[var(--hue-red-ink)]">
          {error}
        </p>
      ) : help ? (
        <p id={`${id}-note`} className="text-[12px] text-[var(--ink-2)]">
          {help}
        </p>
      ) : null}
    </div>
  );
}

export function TextArea({ label, help, value, onChange, rows = 3, placeholder }: { label: string; help?: string; placeholder?: string; value: string; onChange: (value: string) => void; rows?: number }) {
  const id = useId();
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <label htmlFor={id} className="text-[12.5px] font-medium text-[var(--ink-2)]">
        {label}
      </label>
      <textarea id={id} rows={rows} placeholder={placeholder} value={value} onChange={(event) => onChange(event.target.value)} aria-describedby={help ? `${id}-note` : undefined} className={`${FIELD} h-auto py-2 leading-5 max-sm:h-auto`} />
      {help ? (
        <p id={`${id}-note`} className="text-[12px] text-[var(--ink-2)]">
          {help}
        </p>
      ) : null}
    </div>
  );
}
