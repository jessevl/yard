/**
 * @file storageMapStore.ts
 * @description The storage map (what is on each disk and whether it is backed up), read once for every screen that shows it: the Disks list, Overview's card, an app's Data rows and the deploy forms. `load` is cheap to repeat; `useStorageMap` (lib) reloads it when the `disks` or `backups` topics speak, and the folder and share stores reload it after they change something.
 * Used by: the Disks, Overview, App detail, Apps deploy and Backups screens.
 */
import { create } from 'zustand';
import { getStorageMap, requestErrorMessage, type StorageMap } from '@/api';

interface StorageMapState {
  map: StorageMap | null;
  error: string | null;
  load: () => Promise<void>;
}

// Several cards on one screen ask at the same moment; they share one read. A request that comes in while one is on its way
// schedules exactly one more after it, so a change that happened meanwhile is never missed.
let inflight: Promise<void> | null = null;
let again = false;
// True until the read has started, so cards mounting in the same moment join it without asking for a second one.
let fresh = false;

export const useStorageMapStore = create<StorageMapState>()((set) => {
  const read = async () => {
    try {
      set({ map: await getStorageMap(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read where your data lives.') });
    }
  };
  return {
    map: null,
    error: null,
    load: () => {
      if (inflight) {
        if (!fresh) again = true;
        return inflight;
      }
      fresh = true;
      inflight = (async () => {
        await Promise.resolve();
        fresh = false;
        do {
          again = false;
          await read();
        } while (again);
        inflight = null;
      })();
      return inflight;
    },
  };
});
