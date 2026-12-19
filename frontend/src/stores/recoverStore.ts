/**
 * @file recoverStore.ts
 * @description The first-run restore from a settings backup: find the settings restore points with the recovery key and a destination, stage the chosen one, then restart Yard so it is swapped in. Nothing changes on this server until the restart; the form (with its secrets) lives in the component and is dropped with it.
 * Used by: the first-run wizard's restore panel.
 */
import { create } from 'zustand';
import { recoverList, recoverRestart, recoverStage, requestErrorMessage, type RecoverInput, type RestorePoint } from '@/api';

export type RecoverPhase = 'form' | 'finding' | 'points' | 'staging' | 'staged' | 'restarting';

interface RecoverState {
  phase: RecoverPhase;
  points: RestorePoint[];
  error: string | null;
  /** True when Yard can restart itself; otherwise the person restarts the container. */
  canRestart: boolean;
  find: (input: RecoverInput) => Promise<void>;
  stage: (input: RecoverInput, snapshot: string) => Promise<void>;
  restart: () => Promise<void>;
  reset: () => void;
}

const FRESH = { phase: 'form' as RecoverPhase, points: [] as RestorePoint[], error: null as string | null, canRestart: false };

export const useRecoverStore = create<RecoverState>()((set) => ({
  ...FRESH,

  find: async (input) => {
    set({ phase: 'finding', error: null });
    try {
      const points = await recoverList(input);
      if (points.length === 0) set({ phase: 'form', points: [], error: 'There is no Yard settings backup in that place.' });
      else set({ phase: 'points', points });
    } catch (error) {
      set({ phase: 'form', error: requestErrorMessage(error, 'Yard could not open that backup.') });
    }
  },

  stage: async (input, snapshot) => {
    set({ phase: 'staging', error: null });
    try {
      const staged = await recoverStage(input, snapshot);
      set({ phase: 'staged', canRestart: staged.canRestart });
    } catch (error) {
      set({ phase: 'points', error: requestErrorMessage(error, 'Yard could not prepare that backup.') });
    }
  },

  restart: async () => {
    set({ phase: 'restarting', error: null });
    try {
      await recoverRestart();
    } catch (error) {
      set({ phase: 'staged', error: requestErrorMessage(error, 'Yard could not restart.') });
    }
  },

  reset: () => set({ ...FRESH }),
}));
