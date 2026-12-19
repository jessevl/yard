/**
 * @file fields.tsx
 * @description The switch (coral when on), named by its words, for the host screens. Features never import each other, so this is the Host feature's own.
 * Used by: the install plan panel and the Automatic tile.
 */
import { useId, type ReactNode } from 'react';

interface SwitchRowProps {
  label: string;
  description?: ReactNode;
  checked: boolean;
  onChange: (value: boolean) => void;
  disabled?: boolean;
}

export function SwitchRow({ label, description, checked, onChange, disabled = false }: SwitchRowProps) {
  const id = useId();
  return (
    <div className="flex items-center gap-3 py-1.5 text-[13.5px]">
      <span className="min-w-0 flex-1">
        <label htmlFor={id} className="block cursor-pointer text-[var(--ink)]">
          {label}
        </label>
        {description ? <span className="block text-xs text-[var(--ink-2)]">{description}</span> : null}
      </span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        id={id}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={`relative h-5 w-8 flex-shrink-0 rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] disabled:cursor-not-allowed disabled:opacity-60 ${checked ? 'bg-[var(--coral)]' : 'bg-[var(--line-2)]'}`}
      >
        <span aria-hidden="true" className={`absolute left-[3px] top-[3px] h-3.5 w-3.5 rounded-full bg-white shadow-[var(--shadow-pill)] motion-safe:transition-transform ${checked ? 'translate-x-3' : ''}`} />
      </button>
    </div>
  );
}
