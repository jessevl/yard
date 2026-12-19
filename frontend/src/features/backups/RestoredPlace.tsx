/**
 * @file RestoredPlace.tsx
 * @description The finished line of a restore into a folder: where the files landed in the words the Folders screen uses (the folder's name and disk, and the new folder inside it), its path on the box, and, when that Yard folder is shared on the network, how to open it there (the share's Windows and Mac addresses, extended by the folders below the share).
 * Used by: NamesActions and RestoreActions.
 */
import { useEffect } from 'react';
import { Folder, Share2 } from '@/icons/chrome';
import { useStorageMap } from '@/lib/useStorageMap';
import { useSharesStore } from '@/stores/sharesStore';
import { AddressLines } from '@/ui/AddressLines';
import { holderOf } from '@/ui/folderpick/chooserModel';

export function RestoredPlace({ target }: { target: string }) {
  const { map } = useStorageMap();
  const shares = useSharesStore((s) => s.shares);
  useEffect(() => {
    void useSharesStore.getState().load();
  }, []);
  const holder = holderOf(map, target);
  const leaf = target.split('/').filter(Boolean).pop() ?? target;
  const into = holder && holder.below.length > 1 ? holder.below.slice(0, -1) : [];
  // The share that covers the place, the deepest one when several do.
  const share = shares
    .filter((s) => s.folderPath && (target === s.folderPath || target.startsWith(`${s.folderPath.replace(/\/$/, '')}/`)))
    .sort((a, b) => b.folderPath.length - a.folderPath.length)[0];
  const below = share ? target.slice(share.folderPath.replace(/\/$/, '').length).split('/').filter(Boolean) : [];
  const windows = share?.paths.windows ? [share.paths.windows, ...below].join('\\') : '';
  const mac = share?.paths.mac ? [share.paths.mac, ...below.map(encodeURIComponent)].join('/') : '';
  return (
    <div className="flex flex-col gap-2 rounded-2xl bg-[var(--paper-2)] px-3.5 py-3 text-[13px]" data-testid="restored-place">
      <p className="flex min-w-0 items-start gap-2 text-[var(--ink)]">
        <Folder className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
        <span className="min-w-0 [overflow-wrap:anywhere]">
          Your files are in the folder <b>{leaf}</b>
          {holder ? (
            <>
              {', '}
              inside {[holder.name, ...into].join(' › ')} on {holder.disk}.
            </>
          ) : (
            '.'
          )}
        </span>
      </p>
      <p className="break-all font-mono text-[11.5px] text-[var(--ink-2)]">{target}</p>
      {share ? (
        <div className="flex flex-col gap-1">
          <p className="flex items-center gap-2 text-[var(--ink)]">
            <Share2 className="h-4 w-4 flex-shrink-0" aria-hidden="true" />
            This folder is shared on your network as {share.name}. Open it from a computer:
          </p>
          <AddressLines name={share.name} windows={windows} mac={mac} deep />
        </div>
      ) : null}
    </div>
  );
}
