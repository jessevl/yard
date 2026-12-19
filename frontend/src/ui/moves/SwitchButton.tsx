/**
 * @file SwitchButton.tsx
 * @description The switch (coral when on), named by an aria-label, for the move dialog's "Check every file after copying" and the Settings folder rows' "Read-only". Features never import each other, so the shared moves folder keeps its own.
 * Used by: MovePlanDialog and the app Settings folder rows.
 */
export function SwitchButton({ checked, onChange, label, disabled = false, id }: { checked: boolean; onChange: (value: boolean) => void; label: string; disabled?: boolean; id?: string }) {
  return (
    <button
      type="button"
      id={id}
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative h-5 w-8 flex-shrink-0 rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--paper)] disabled:cursor-not-allowed disabled:opacity-60 ${checked ? 'bg-[var(--coral)]' : 'bg-[var(--line-2)]'}`}
    >
      <span aria-hidden="true" className={`absolute left-[3px] top-[3px] h-3.5 w-3.5 rounded-full bg-white shadow-[var(--shadow-pill)] motion-safe:transition-transform ${checked ? 'translate-x-3' : ''}`} />
    </button>
  );
}
