/**
 * @file sharesStore.ts
 * @description Shares and Samba's state: the list with the folders and people an editor can pick, and saving, deleting and applying. A save the server accepted but could not apply to Samba keeps a warning for the screen to show.
 * Used by: the Shares screen.
 */
import { create } from 'zustand';
import {
  applyShares,
  createShare,
  deleteShare,
  getShareOptions,
  listShares,
  requestErrorMessage,
  updateShare,
  type Share,
  type ShareFolder,
  type ShareInput,
  type ShareLevel,
  type SharePerson,
  type SharesStatus,
} from '@/api';
import { useStorageMapStore } from './storageMapStore';

interface SharesState {
  shares: Share[];
  status: SharesStatus | null;
  folders: ShareFolder[];
  people: SharePerson[];
  loaded: boolean;
  error: string | null;
  /** The server's word that Samba was not updated yet; shown until the next load. */
  warning: string | null;
  load: () => Promise<void>;
  /** Saves a new share (no id) or replaces one. Throws the request error for the editor to show. */
  save: (id: string | null, input: ShareInput) => Promise<void>;
  /** Gives one person access to several shares in one go (the shares' other settings and people stay as they are); throws the first problem. */
  grantAccess: (personId: string, grants: Record<string, ShareLevel>) => Promise<void>;
  /** Resolves with the problem in words, or null once the share is gone. */
  remove: (id: string) => Promise<string | null>;
  apply: () => Promise<void>;
}

const byName = (a: Share, b: Share) => a.name.localeCompare(b.name);

export const useSharesStore = create<SharesState>()((set, get) => ({
  shares: [],
  status: null,
  folders: [],
  people: [],
  loaded: false,
  error: null,
  warning: null,

  load: async () => {
    try {
      // The options feed the editor; a failure there must not hide the shares.
      const [list, options] = await Promise.all([listShares(), getShareOptions().catch(() => null)]);
      set({
        shares: [...list.shares].sort(byName),
        status: list.status,
        folders: options?.folders ?? get().folders,
        people: options?.people ?? get().people,
        loaded: true,
        error: null,
      });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read the shares.') });
    }
  },

  save: async (id, input) => {
    const saved = id ? await updateShare(id, input) : await createShare(input);
    const others = get().shares.filter((share) => share.id !== saved.share.id);
    set({ shares: [...others, saved.share].sort(byName), warning: saved.warning ?? null, error: null });
    void get().load();
    void useStorageMapStore.getState().load();
  },

  grantAccess: async (personId, grants) => {
    for (const share of get().shares) {
      const level = grants[share.id];
      if (!level) continue;
      const input: ShareInput = {
        name: share.name,
        folder: share.folder,
        guests: share.guests,
        recycleDays: share.recycleDays,
        browseable: share.browseable,
        timeMachine: share.timeMachine,
        tmQuotaGB: share.tmQuotaGB,
        access: [...share.access.filter((a) => a.user !== personId).map((a) => ({ user: a.user, level: a.level })), { user: personId, level }],
      };
      await updateShare(share.id, input);
    }
    await get().load();
    void useStorageMapStore.getState().load();
  },

  remove: async (id) => {
    try {
      const answer = await deleteShare(id);
      set({ shares: get().shares.filter((share) => share.id !== id), warning: answer.warning ?? null, error: null });
      void get().load();
      void useStorageMapStore.getState().load();
      return null;
    } catch (error) {
      return requestErrorMessage(error, "Yard could not delete the share.");
    }
  },

  apply: async () => {
    let failure: string | null;
    try {
      const answer = await applyShares();
      failure = answer.warning ?? null;
    } catch (error) {
      failure = requestErrorMessage(error, 'Yard could not update Samba.');
    }
    await get().load();
    set({ warning: failure });
  },
}));
