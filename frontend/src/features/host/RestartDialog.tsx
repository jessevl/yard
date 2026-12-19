/**
 * @file RestartDialog.tsx
 * @description Restart the server: says what happens (apps stop in order, the server restarts, the apps start again), offers the 10-minute warning to share users, and keeps the button off until the word `restart` is typed, as AGENTS.md asks for anything that takes the server down. The request carries the typed word; the server checks it again.
 * Used by: the Host updates page, the graphics card's dialogs.
 */
import { useState } from 'react';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';

export function RestartDialog({ reasons, onClose }: { reasons: string[]; onClose: () => void }) {
  const [warn, setWarn] = useState(true);

  // On success the store holds the job and the page swaps this dialog for its log.
  const go = async (typed: string): Promise<string | null> => {
    const ok = await useHostUpdatesStore.getState().restart(typed.toLowerCase(), warn);
    return ok ? null : (useHostUpdatesStore.getState().actionError ?? 'Yard could not restart the server.');
  };

  return (
    <ConfirmDialog title="Restart the server" actionLabel="Restart the server" word="restart" ignoreCase onConfirm={go} onClose={onClose}>
      <p>
        Yard stops your apps one by one, then restarts the server. Shares and apps are unreachable for a few minutes. Apps that were running start again by themselves, in order, once the server is back.
      </p>
      {reasons.length > 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">Needed after updating: {reasons.join(', ')}.</p> : null}
      <label className="flex items-start gap-2.5">
        <input type="checkbox" checked={warn} onChange={(e) => setWarn(e.target.checked)} className="mt-1" />
        <span>
          Warn share users first
          <span className="block text-[12.5px] text-[var(--ink-2)]">Yard waits 10 minutes and posts it to the activity feed. You can cancel the restart in that time.</span>
        </span>
      </label>
    </ConfirmDialog>
  );
}
