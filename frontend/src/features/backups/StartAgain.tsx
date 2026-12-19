/**
 * @file StartAgain.tsx
 * @description What a destination whose backups were deleted outside Yard shows: one sentence on what happened
 * and Start again, which makes a new, empty backup store in the same place. The next backup fills it; the old restore
 * points do not come back. Yard never does this by itself.
 * Used by: DestinationCard and DestinationPanel.
 */
import { useState } from 'react';
import type { Destination } from '@/api';
import { useBackupsStore } from '@/stores/backupsStore';
import { CORAL_BUTTON } from '@/ui/controls';

interface Props {
  destination: Destination;
  /** The card's short form: one line and the button. */
  short?: boolean;
}

export function StartAgain({ destination: d, short = false }: Props) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const start = async () => {
    setBusy(true);
    setError(null);
    const problem = await useBackupsStore.getState().startAgain(d.id);
    setBusy(false);
    setError(problem);
  };
  return (
    <div className="flex flex-col gap-2 text-[12.5px] text-[var(--ink)]">
      <p>
        {short
          ? 'The backups here were deleted outside Yard.'
          : `The backups at ${d.name} were deleted outside Yard, so nothing can be added to them. Start again makes a new, empty store in the same place; the next backup fills it. The restore points that were there do not come back.`}
      </p>
      <div>
        <button type="button" className={CORAL_BUTTON} onClick={() => void start()} disabled={busy} aria-label={`Start again at ${d.name}`}>
          {busy ? 'Starting again…' : 'Start again'}
        </button>
      </div>
      {error ? (
        <p role="alert" style={{ color: 'var(--hue-red-ink)' }}>
          {error}
        </p>
      ) : null}
    </div>
  );
}
