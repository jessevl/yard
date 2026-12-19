/**
 * @file RestartOffer.tsx
 * @description The end of a settings restore: Yard has the settings ready and applies them when it restarts. Says what the restart does, offers "Restart Yard now" (or says to restart the container when Yard cannot restart itself) and, once asked, shows "Yard is restarting…" and reloads the page when Yard answers again.
 * Used by: RestoreSettings, RestoreEverything.
 */
import { useState } from 'react';
import { useReloadWhenBack } from '@/lib/useReloadWhenBack';
import { useRestoreStore } from '@/stores/restoreStore';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';

export function RestartOffer({ canRestart }: { canRestart: boolean }) {
  const [restarting, setRestarting] = useState(false);
  const error = useRestoreStore((s) => s.error);
  useReloadWhenBack(restarting);
  if (restarting) {
    return (
      <p role="status" className="text-[13px] text-[var(--ink)]" data-testid="restarting">
        Yard is restarting… This page reloads when it is back.
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-2" data-testid="restart-offer">
      <p className="text-[13px] text-[var(--ink)]">The settings are ready. Yard applies them when it restarts, and everyone signs in again. The settings it has now are kept beside them.</p>
      <ErrorLine message={error} />
      {canRestart ? (
        <div>
          <button type="button" className={CORAL_BUTTON} onClick={() => void useRestoreStore.getState().restartYard().then((ok) => setRestarting(ok))}>
            Restart Yard now
          </button>
        </div>
      ) : (
        <p className="text-[12.5px] text-[var(--ink-2)]">Yard cannot restart itself here. Restart the yard container to finish.</p>
      )}
    </div>
  );
}
