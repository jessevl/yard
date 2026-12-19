/**
 * @file recoveryKeyStore.ts
 * @description The recovery key. The key is fetched only when the person asks to see it (the server audits each view), held in memory while shown and dropped on hide; it is never written to storage.
 * Used by: the recovery key card on the Backups page.
 */
import { create } from 'zustand';
import { confirmRecoveryKey, getRecoveryKey, requestErrorMessage, type RecoveryKey } from '@/api';

interface RecoveryKeyState {
  shown: RecoveryKey | null;
  error: string | null;
  show: () => Promise<void>;
  hide: () => void;
  /** Records that the person saved the key; resolves to whether it worked. */
  confirm: () => Promise<boolean>;
}

export const useRecoveryKeyStore = create<RecoveryKeyState>()((set) => ({
  shown: null,
  error: null,

  show: async () => {
    try {
      set({ shown: await getRecoveryKey(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the recovery key.') });
    }
  },

  hide: () => set({ shown: null }),

  confirm: async () => {
    try {
      const { confirmedAt } = await confirmRecoveryKey();
      set((s) => ({ shown: s.shown ? { ...s.shown, confirmedAt } : null, error: null }));
      return true;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not record that.') });
      return false;
    }
  },
}));
