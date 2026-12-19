/**
 * @file prebuiltStore.ts
 * @description The pre-built apps catalogue as the page shows it: every entry with its state, version and placement, and the Files disks an install can choose between. Install itself stays in the suite store (Yard apps install through the suite endpoints).
 * Used by: the Pre-built apps page.
 */
import { create } from 'zustand';
import { listDisks, listPrebuilt, requestErrorMessage, type Disk, type PrebuiltEntry } from '@/api';

interface PrebuiltState {
  entries: PrebuiltEntry[];
  disks: Disk[];
  loaded: boolean;
  error: string | null;
  load: () => Promise<void>;
  /** Only the disks, for the first-run step, which has no use for the list. */
  loadDisks: () => Promise<void>;
  reset: () => void;
}

export const useCatalogueStore = create<PrebuiltState>()((set, get) => ({
  entries: [],
  disks: [],
  loaded: false,
  error: null,

  load: async () => {
    try {
      set({ entries: await listPrebuilt(), loaded: true, error: null });
    } catch (reason) {
      set({ loaded: true, error: requestErrorMessage(reason, 'Yard could not read the pre-built apps.') });
    }
    await get().loadDisks();
  },

  // Best effort: without the disks, "Change" has nothing to offer.
  loadDisks: async () => {
    const disks = await listDisks().catch(() => null);
    if (disks) set({ disks: disks.disks });
  },

  reset: () => set({ entries: [], disks: [], loaded: false, error: null }),
}));
