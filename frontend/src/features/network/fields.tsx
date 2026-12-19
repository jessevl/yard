/**
 * @file fields.tsx
 * @description The form parts of the Network screens, drawn as Yard's forms (`.field`, `.inp`, `.opt`): a labelled text field with help and a switch row named by its words. Features never import each other, so these are this feature's own.
 * Used by: RouteEditor and DomainsTab.
 */
import { useId, type InputHTMLAttributes, type ReactNode } from 'react';

const INPUT =
  'h-[38px] w-full min-w-0 rounded-xl border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13.5px] text-[var(--ink)] placeholder:text-[var(--ink-3)] focus-visible:border-[var(--coral)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:bg-[var(--paper-2)] disabled:text-[var(--ink-2)]';

interface FieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange'> {
  label: string;
  help?: ReactNode;
  value: string;
  onChange: (value: string) => void;
}

export function Field({ label, help, value, onChange, className = '', ...input }: FieldProps) {
  const id = useId();
  return (
    <div className={`flex min-w-0 flex-col gap-1.5 ${className}`}>
      <label htmlFor={id} className="text-[12.5px] font-[550] text-[var(--ink)]">
        {label}
      </label>
      <input id={id} value={value} onChange={(event) => onChange(event.target.value)} aria-describedby={help ? `${id}-help` : undefined} className={INPUT} {...input} />
      {help ? (
        <p id={`${id}-help`} className="text-xs text-[var(--ink-2)]">
          {help}
        </p>
      ) : null}
    </div>
  );
}

interface SwitchRowProps {
  label: string;
  description?: ReactNode;
  checked: boolean;
  onChange: (value: boolean) => void;
  disabled?: boolean;
}

/** A setting that is on or off (`.opt`): its words on the left, the switch (coral when on) on the right, named by the words. */
export function SwitchRow({ label, description, checked, onChange, disabled = false }: SwitchRowProps) {
  const id = useId();
  const switchId = `${id}-switch`;
  return (
    <div className="flex items-center gap-3 py-1.5 text-[13.5px]">
      <span className="min-w-0 flex-1">
        <label id={id} htmlFor={switchId} className="block cursor-pointer text-[var(--ink)]">
          {label}
        </label>
        {description ? <span className="block text-xs text-[var(--ink-2)]">{description}</span> : null}
      </span>
      <button
        id={switchId}
        type="button"
        role="switch"
        aria-checked={checked}
        aria-labelledby={id}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={`relative h-5 w-8 flex-shrink-0 rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] disabled:cursor-not-allowed disabled:opacity-60 ${checked ? 'bg-[var(--coral)]' : 'bg-[var(--line-2)]'}`}
      >
        <span aria-hidden="true" className={`absolute left-[3px] top-[3px] h-3.5 w-3.5 rounded-full bg-white shadow-[var(--shadow-pill)] motion-safe:transition-transform ${checked ? 'translate-x-3' : ''}`} />
      </button>
    </div>
  );
}

/** One choice of a radio group, as a card (who can open a route). */
export function Option({ on, disabled, title, children, onPick }: { on: boolean; disabled?: boolean; title: string; children: ReactNode; onPick: () => void }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      disabled={disabled}
      onClick={onPick}
      className={`flex items-start gap-3 rounded-2xl border p-3 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed ${on ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'} ${disabled && !on ? 'opacity-60' : ''}`}
    >
      <span aria-hidden="true" className={`mt-0.5 grid h-4 w-4 flex-shrink-0 place-items-center rounded-full border-2 ${on ? 'border-[var(--coral-strong)]' : 'border-[var(--line-2)]'}`}>
        {on ? <span className="h-2 w-2 rounded-full bg-[var(--coral-strong)]" /> : null}
      </span>
      <span className="min-w-0">
        <span className="block text-[13.5px] font-[600] text-[var(--ink)]">{title}</span>
        <span className="block text-[12.5px] text-[var(--ink-2)]">{children}</span>
      </span>
    </button>
  );
}
