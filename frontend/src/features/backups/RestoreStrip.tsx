/**
 * @file RestoreStrip.tsx
 * @description "Get something back" at the top of Backups: one sentence that says how restoring works (pick a day, tick a file or folder, put it back, put it in another folder or download it) and a button that opens the restore panel for a backup, with a choice of backup when there are several.
 * Used by: BackupsPage.
 */
import { useState } from 'react';
import type { BackupJob } from '@/api';
import { Download } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';

export function RestoreStrip({ jobs, onRestore }: { jobs: readonly BackupJob[]; onRestore: (jobId: string) => void }) {
  const [chosen, setChosen] = useState('');
  const withPoints = jobs.filter((j) => j.status.destinations.some((d) => d.lastSuccess));
  if (withPoints.length === 0) return null;
  const id = withPoints.some((j) => j.id === chosen) ? chosen : (withPoints[0]?.id ?? '');
  return (
    <section aria-label="Get something back" className="flex flex-wrap items-center gap-x-4 gap-y-2.5 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-[18px] py-3" data-testid="restore-strip">
      <div className="min-w-[220px] flex-[1_1_320px]">
        <h2 className="text-[14px] font-semibold text-[var(--ink)]">Get a file or folder back</h2>
        <p className="text-[12.5px] text-[var(--ink-2)]">Pick a day, tick what you need, then put it back in its place, in another folder, or download it.</p>
      </div>
      {withPoints.length > 1 ? (
        <select
          aria-label="Restore from backup"
          value={id}
          onChange={(e) => setChosen(e.target.value)}
          className="h-9 max-w-full rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
        >
          {withPoints.map((j) => (
            <option key={j.id} value={j.id}>
              {j.name}
            </option>
          ))}
        </select>
      ) : null}
      <button type="button" className={OUTLINE_BUTTON} onClick={() => onRestore(id)}>
        <Download className="h-4 w-4" aria-hidden="true" />
        Find a file to restore
      </button>
    </section>
  );
}
