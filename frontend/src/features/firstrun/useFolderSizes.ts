/**
 * @file useFolderSizes.ts
 * @description Sizes for the folders of the Bring data in step, from the moves plan and nothing else: each folder is planned once as a copy-in to a new folder (one dry run at a time, so a USB disk is never read by several at once), and the plan's `totalBytes` is the folder's size. The plans are kept: "Copy" reuses a plan that is still fresh and has the destination the person chose, instead of counting the files twice, and a plan still being asked for is shared (Copy waits for it, a re-run of the effect does not ask again), so each folder and destination is planned once at a time. A plan that fails (or says rsync is missing) leaves the row without a size.
 * Used by: BringStep.
 */
import { useCallback, useEffect, useRef, useState } from 'react';
import { planMove, type Move, type SetupDisk } from '@/api';
import { copyInRequest, type Destination } from './bringPlan';

export type FolderSize = number | 'counting' | 'unknown';

export interface SizedFolder {
  disk: SetupDisk;
  target: SetupDisk | null;
  folders: readonly { name: string }[];
}

export const folderKey = (serial: string, folder: string) => `${serial}/${folder}`;

/** A plan can be started for 30 minutes; one with under a minute left is planned again. */
const MIN_LEFT_MS = 60_000;

export function useFolderSizes(sources: readonly SizedFolder[]) {
  const [sizes, setSizes] = useState<Record<string, FolderSize>>({});
  const plans = useRef<Record<string, { destination: Destination; move: Move }>>({});
  // The plan being asked for, by folder and destination: Copy pressed while the sizing is still counting that folder, or the
  // effect running again, must wait for it and not plan the folder a second time (seen as a double plan on a slow box).
  const pending = useRef<Record<string, Promise<Move>>>({});

  /** A kept plan for this folder and destination that can still be started, or null. */
  const fresh = useCallback((id: string, destination: Destination): Move | null => {
    const kept = plans.current[id];
    const expires = kept?.move.plan ? Date.parse(kept.move.plan.expires) : 0;
    return kept && kept.destination === destination && kept.move.plan && expires - Date.now() > MIN_LEFT_MS ? kept.move : null;
  }, []);

  /** The plan for a folder and destination: the kept one, the one already being asked for, or a new one (kept when it answers). */
  const planOnce = useCallback(
    (disk: SetupDisk, folder: string, destination: Destination, target: SetupDisk): Promise<Move> => {
      const id = folderKey(disk.id, folder);
      const kept = fresh(id, destination);
      if (kept) return Promise.resolve(kept);
      const slot = `${id}\u0000${destination}`;
      const waiting = pending.current[slot];
      if (waiting) return waiting;
      const asked = planMove(copyInRequest(disk, folder, destination, target))
        .then((move) => {
          plans.current[id] = { destination, move };
          return move;
        })
        .finally(() => {
          delete pending.current[slot];
        });
      pending.current[slot] = asked;
      return asked;
    },
    [fresh],
  );

  useEffect(() => {
    let live = true;
    void (async () => {
      let stop = false;
      for (const source of sources) {
        if (!source.target) continue;
        for (const folder of source.folders) {
          if (!live || stop) return;
          const id = folderKey(source.disk.id, folder.name);
          setSizes((s) => ({ ...s, [id]: 'counting' }));
          try {
            const move = await planOnce(source.disk, folder.name, 'folder', source.target);
            if (!live) return;
            if (move.plan?.rsyncMissing) stop = true; // every other dry run would fail the same way
            const item = move.plan?.items[0];
            setSizes((s) => ({ ...s, [id]: item && !move.plan?.rsyncMissing ? item.totalBytes : 'unknown' }));
          } catch {
            if (live) setSizes((s) => ({ ...s, [id]: 'unknown' }));
          }
        }
      }
    })();
    return () => {
      live = false;
    };
  }, [sources, planOnce]);

  return { sizes, planOnce };
}
