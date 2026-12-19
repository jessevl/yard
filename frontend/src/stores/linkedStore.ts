/**
 * @file linkedStore.ts
 * @description The folders Drift can see: the linked list read from Yard, and changing it. A change starts a job that rewrites Drift's settings and recreates it, so `change` keeps the job (for the panel's progress line) and follows it until it ends, then reads the list again; a failed job's error is kept for the panel.
 * Used by: App detail's side panel (LinkedFoldersSection).
 */
import { create } from 'zustand';
import { getJob, getSuiteLinked, isFinished, requestErrorMessage, setSuiteLinked, type Job, type LinkedFolders, type SuiteId } from '@/api';

interface LinkedState {
  /** Per app id; absent until the first read. */
  apps: Record<string, LinkedFolders | undefined>;
  /** The app whose change is running, and its job. */
  busy: string | null;
  job: Job | undefined;
  errors: Record<string, string | undefined>;
  load: (id: SuiteId) => Promise<void>;
  /** Links exactly these folders. */
  change: (id: SuiteId, folders: string[]) => Promise<void>;
}

const POLL_MS = 800;
const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export const useLinkedStore = create<LinkedState>()((set, get) => ({
  apps: {},
  busy: null,
  job: undefined,
  errors: {},

  load: async (id) => {
    try {
      const data = await getSuiteLinked(id);
      set((s) => ({ apps: { ...s.apps, [id]: data } }));
    } catch (reason) {
      set((s) => ({ errors: { ...s.errors, [id]: requestErrorMessage(reason, 'Yard could not read the linked folders.') } }));
    }
  },

  change: async (id, folders) => {
    const fail = (message: string) => set((s) => ({ errors: { ...s.errors, [id]: message } }));
    set((s) => ({ busy: id, job: undefined, errors: { ...s.errors, [id]: '' } }));
    try {
      let job = await getJob(await setSuiteLinked(id, folders));
      set({ job });
      while (!isFinished(job)) {
        await sleep(POLL_MS);
        job = await getJob(job.id);
        set({ job });
      }
      if (job.status !== 'succeeded') fail(job.error || 'Yard could not restart the app.');
    } catch (reason) {
      fail(requestErrorMessage(reason, 'Yard could not change the linked folders.'));
    }
    await get().load(id);
    set({ busy: null });
  },
}));
