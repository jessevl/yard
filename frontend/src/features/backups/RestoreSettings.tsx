/**
 * @file RestoreSettings.tsx
 * @description Putting Yard's own settings back from a restore point: no file list, because the settings are one thing. A card says what comes back (people and their passwords, shares, disks, backup jobs and destinations, app definitions) and what does not (the apps' own data), then a typed confirmation `restore settings`, the coral button, and the restart (RestartOffer).
 * Used by: RestorePanel.
 */
import { useState } from 'react';
import { useRestoreStore } from '@/stores/restoreStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { ChoiceCard } from './ChoiceCard';
import { RestartOffer } from './RestartOffer';

export function RestoreSettings({ destination, snapshot, day }: { destination: string; snapshot: string; day: string }) {
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [staged, setStaged] = useState<{ canRestart: boolean } | null>(null);
  const error = useRestoreStore((s) => s.error);

  const start = async () => {
    setBusy(true);
    const result = await useRestoreStore.getState().restoreSettings(destination, snapshot, typed);
    setBusy(false);
    if (result) setStaged(result);
  };

  return (
    <div className="flex flex-col gap-2.5">
      <ChoiceCard checked onChange={() => undefined} title={`Yard’s settings as they were on ${day}`} line="People and their passwords, shares, disks, backup jobs and destinations, and app definitions come back.">
        <p className="text-[12.5px] text-[var(--ink-2)]">The apps’ own data does not: restore those apps afterwards, or choose Everything in this backup. Yard restarts and everyone signs in again.</p>
      </ChoiceCard>
      {staged ? (
        <RestartOffer canRestart={staged.canRestart} />
      ) : (
        <>
          <TextField label="Type restore settings to confirm" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
          <ErrorLine message={error} />
          <div>
            <button type="button" className={CORAL_BUTTON} disabled={typed !== 'restore settings' || busy} onClick={() => void start()}>
              {busy ? 'Starting…' : 'Put settings back'}
            </button>
          </div>
        </>
      )}
    </div>
  );
}
