/**
 * @file ChoiceCard.tsx
 * @description A radio as a card: a title, a line under it and a size at the end; the chosen card is coral. Used for "Everything or some files" and "A folder you choose or where they were". A real radio input inside a label, so it works by keyboard.
 * Used by: RestorePanel and RestoreActions.
 */
import type { ReactNode } from 'react';

interface Props {
  checked: boolean;
  onChange: () => void;
  title: string;
  line: ReactNode;
  size?: string;
  disabled?: boolean;
  /** Radios of one group share a name so arrow keys move between them. */
  name?: string;
  /** A line icon before the title. */
  icon?: ReactNode;
  children?: ReactNode;
}

export function ChoiceCard({ checked, onChange, title, line, size = '', disabled = false, name, icon, children }: Props) {
  return (
    <div
      className={`flex min-w-0 flex-col gap-2 rounded-2xl border px-3.5 py-3 ${checked ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'} ${disabled ? 'opacity-60' : ''}`}
    >
      <label className={`flex min-w-0 items-center gap-3 ${disabled ? '' : 'cursor-pointer'}`}>
        <input type="radio" name={name} checked={checked} disabled={disabled} onChange={onChange} className="h-4 w-4 accent-[var(--coral-strong)]" />
        {icon ? <span className="flex h-4 w-4 flex-shrink-0 items-center justify-center text-[var(--ink-2)]">{icon}</span> : null}
        <span className="min-w-0 flex-1">
          <span className="block text-[13.5px] font-[650] text-[var(--ink)]">{title}</span>
          <span className="block text-xs text-[var(--ink-2)]">{line}</span>
        </span>
        {size ? <span className="text-[12.5px] tabular-nums text-[var(--ink-2)]">{size}</span> : null}
      </label>
      {children}
    </div>
  );
}
