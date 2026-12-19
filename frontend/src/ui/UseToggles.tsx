/**
 * @file UseToggles.tsx
 * @description The App data and Files switches of a disk: two toggle buttons, at least one on. On the system disk App data is always on and disabled with the reason as its title; the last one on cannot be turned off.
 * Used by: the Disks screen and the first-run Disks step.
 */
import type { DiskPurpose } from '@/api';

const KINDS: { value: DiskPurpose; label: string }[] = [
  { value: 'apps', label: 'App data' },
  { value: 'files', label: 'Files' },
];

export function UseToggles({ use, system = false, label, onChange }: { use: readonly DiskPurpose[]; system?: boolean; label: string; onChange: (use: DiskPurpose[]) => void }) {
  return (
    <div role="group" aria-label={label} className="inline-flex flex-shrink-0 gap-0.5 rounded-full border border-[var(--line-2)] bg-[var(--paper)] p-0.5">
      {KINDS.map((kind) => {
        const on = use.includes(kind.value);
        const locked = system && kind.value === 'apps';
        const last = on && use.length <= 1;
        const title = locked ? 'The system disk always keeps app data.' : last ? 'A disk needs at least one use. Turn the other on first.' : undefined;
        return (
          <button
            key={kind.value}
            type="button"
            aria-pressed={on}
            disabled={locked || last}
            title={title}
            onClick={() => onChange(on ? use.filter((u) => u !== kind.value) : [...use, kind.value])}
            className="inline-flex h-7 items-center rounded-full px-3 text-[13px] font-medium text-[var(--ink-2)] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-default disabled:hover:text-[var(--ink-2)] aria-pressed:bg-[var(--paper-3)] aria-pressed:text-[var(--ink)]"
          >
            {kind.label}
          </button>
        );
      })}
    </div>
  );
}
