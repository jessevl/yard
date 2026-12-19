/**
 * @file fields.tsx
 * @description The form parts of the Shares screen, drawn as Yard's forms: a switch row named by its words, and a row of copyable text (a connection path). Features never import each other, so these are this feature's own.
 * Used by: ShareEditor and ConnectPaths.
 */
import { useId, useState, type ReactNode } from 'react';
import { Check, Copy } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { readable } from '@/ui/addressText';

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

/** One line of text people type or paste, with a button that copies it. */
export function CopyRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false);
  const copy = () => {
    void navigator.clipboard?.writeText(value).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };
  return (
    <div className="flex flex-wrap items-center gap-2.5">
      <span className="w-[72px] flex-shrink-0 text-[12.5px] font-[550] text-[var(--ink-2)]">{label}</span>
      <code className="min-w-0 flex-[1_1_220px] truncate rounded-[var(--radius-tree)] bg-[var(--paper-2)] px-2.5 py-1.5 font-mono text-[12.5px] text-[var(--ink)]">{readable(value)}</code>
      <button type="button" onClick={copy} aria-label={`Copy the ${label} path`} className={OUTLINE_BUTTON}>
        {copied ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
        {copied ? 'Copied' : 'Copy'}
      </button>
    </div>
  );
}
