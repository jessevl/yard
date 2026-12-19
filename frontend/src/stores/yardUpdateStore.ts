/**
 * @file yardUpdateStore.ts
 * @description Yard's own update (docs/api/selfupdate.md). The update replaces Yard's container, so the page loses its connection mid-way: while `updatingJob` is set, or reads fail with no answer, the store keeps polling and sets `offline`; when Yard answers again `lastOutcome` says whether it succeeded, rolled back or failed. `starting` covers the moments between the click and the first status that names the job.
 * Used by: the Yard tile on Updates, the Updates page’s Check now, the Overview parcel and the yard picture.
 */
import { create } from 'zustand';
import { checkYardUpdate, clearYardToken, getYardStatus, requestErrorMessage, saveYardToken, startYardUpdate, statusOf, type YardStatus } from '@/api';

interface YardUpdateState {
  status: YardStatus | null;
  error: string | null;
  actionError: string | null;
  checking: boolean;
  /** True from the click until Yard answers again after the update. */
  updating: boolean;
  offline: boolean;
  jobId: string | null;
  load: () => Promise<void>;
  check: () => Promise<void>;
  update: (version?: string) => Promise<void>;
  saveToken: (token: string) => Promise<boolean>;
  clearToken: () => Promise<void>;
}

/** No answer, or a gateway answering for a Yard that is restarting. */
function unreachable(error: unknown): boolean {
  return [0, 502, 503, 504].includes(statusOf(error));
}

export const useYardUpdateStore = create<YardUpdateState>()((set, get) => ({
  status: null,
  error: null,
  actionError: null,
  checking: false,
  updating: false,
  offline: false,
  jobId: null,

  load: async () => {
    try {
      const status = await getYardStatus();
      // Updating ends when no job runs and Yard answers; the outcome is then in `lastOutcome`.
      set({ status, error: null, offline: false, updating: Boolean(status.updatingJob), jobId: status.updatingJob || null });
    } catch (error) {
      if (unreachable(error)) set((s) => ({ offline: s.updating ? true : s.offline }));
      else set({ error: requestErrorMessage(error, 'Yard could not read its own version.') });
    }
  },

  check: async () => {
    set({ checking: true, actionError: null });
    try {
      set({ status: await checkYardUpdate(), checking: false });
    } catch (error) {
      set({ checking: false, actionError: requestErrorMessage(error, 'Yard could not check for a new version.') });
    }
  },

  update: async (version) => {
    set({ actionError: null });
    try {
      const started = await startYardUpdate(version);
      set({ updating: true, jobId: started.jobId, offline: false });
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not start the update.') });
    }
  },

  saveToken: async (token) => {
    set({ actionError: null });
    try {
      set({ status: await saveYardToken(token) });
      await get().check();
      return true;
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not save the token.') });
      return false;
    }
  },

  clearToken: async () => {
    try {
      set({ status: await clearYardToken() });
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not remove the token.') });
    }
  },
}));
