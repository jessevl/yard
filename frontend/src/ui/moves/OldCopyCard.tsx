/**
 * @file OldCopyCard.tsx
 * @description What is left after an app's files or app data moved ("Done: the old copy"): a card that says the old copy is still on the first disk, how big it is and where the app runs now, with "Remove old copy…" (the typed confirmation) and "Move back" (plans a move to the first disk). Shown only while the old copy can be removed.
 * Used by: the app's Storage tiles on the Overview tab.
 */
import { useState } from 'react';
import type { Move } from '@/api';
import { Folder } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { moveDiskName } from '@/lib/moveText';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { moveBackRequest } from './moveChoices';
import { MovePlanDialog } from './MovePlanDialog';
import { RemoveOldCopyDialog } from './RemoveOldCopyDialog';

export function OldCopyCard({ move, appName }: { move: Move; appName: string }) {
  const [asking, setAsking] = useState<'remove' | 'back' | null>(null);
  const from = moveDiskName(move, move.sourceDisk);
  const to = moveDiskName(move, move.destDisk);
  const bytes = move.plan?.totalBytes ?? 0;
  return (
    <section aria-label="Old copy" className="flex min-w-0 flex-col gap-2.5 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4" data-testid={`old-copy-${move.id}`}>
      <div className="flex items-center gap-3">
        <GlyphTile size={30}>
          <Folder className="h-4 w-4" aria-hidden="true" />
        </GlyphTile>
        <div className="min-w-0">
          <b className="block truncate text-[13.5px] font-semibold text-[var(--ink)]">Old copy on {from}</b>
          <span className="block text-[12.5px] text-[var(--ink-2)]">
            {bytes > 0 ? `${formatBytes(bytes)} · ` : ''}
            {appName} uses {to} now
          </span>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={OUTLINE_BUTTON} onClick={() => setAsking('remove')}>
          Remove old copy…
        </button>
        <button type="button" className="inline-flex h-8 items-center rounded-full bg-[var(--paper-3)] px-3.5 text-[13px] font-medium text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" onClick={() => setAsking('back')}>
          Move back
        </button>
      </div>
      {asking === 'remove' ? <RemoveOldCopyDialog move={move} onClose={() => setAsking(null)} /> : null}
      {asking === 'back' ? <MovePlanDialog request={moveBackRequest(move)} onClose={() => setAsking(null)} /> : null}
    </section>
  );
}
