/**
 * @file FilesSplitOffer.tsx
 * @description The offer on an app whose files are still inside `./data`: "Files are on the system disk. Move them to data (8 TB)?" with a button that opens the usual Move plan sheet for the app's files. It shows only while a Files disk other than the one holding ./data is ready and no move of the app is open, and it asks the catalogue to reload when a move of the app changes state, so the line goes away once the files are over there.
 * Used by: the Pre-built apps page (a row) and the app's Data section.
 */
import { useEffect, useRef, useState } from 'react';
import type { Disk, Move, Placement } from '@/api';
import { HardDrive } from '@/icons/chrome';
import { splitOffer } from '@/lib/prebuiltText';
import { appFilesRequest } from '@/lib/moveRequests';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { MovePlanDialog } from '@/ui/moves/MovePlanDialog';

interface Props {
  slug: string;
  /** The app's name for the button's label. */
  name: string;
  placement: Placement | undefined;
  disks: readonly Disk[];
  /** The moves, from `useMoves`; null while they load. */
  moves: readonly Move[] | null;
}

export function FilesSplitOffer({ slug, name, placement, disks, moves }: Props) {
  const [asking, setAsking] = useState(false);
  // The placement comes from the catalogue: read it again when a move of this app changes, or the offer would outlive the move.
  const key = (moves ?? []).filter((m) => m.app === slug).map((m) => `${m.id}:${m.state}`).join(',');
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    void useCatalogueStore.getState().load();
  }, [key]);

  const offer = splitOffer(slug, placement, disks, moves);
  if (!offer) return null;
  return (
    <>
      <div className="flex flex-col gap-2 rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3 py-2.5 text-[12.5px] text-[var(--ink)]" data-testid={`files-split-${slug}`}>
        <p className="flex items-start gap-2">
          <HardDrive className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
          <span className="min-w-0 flex-1">{offer.sentence}</span>
        </p>
        <button type="button" className={`${OUTLINE_BUTTON} self-start`} aria-label={`Move the files of ${name} to ${offer.to.name}`} onClick={() => setAsking(true)}>
          Move files…
        </button>
      </div>
      {asking ? <MovePlanDialog request={appFilesRequest(slug, offer.to.serial)} onClose={() => setAsking(false)} /> : null}
    </>
  );
}
