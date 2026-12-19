/**
 * @file dbAdminStore.ts
 * @description The database admin switch of the suite apps: which apps have one, whether it is on and whether Yard manages the app's accounts, read from the suite list, and the change itself. Under Yard the switch also gives the app's superuser a new random password, kept here in memory only while it is shown (never stored, never in the list). Turning it on or off starts a job that recreates the app, so `set` follows the job until it ends and then reads the list again; a failed job's error is kept per app for the panel to show.
 * Used by: App detail's side panel (DatabaseAdminSection).
 */
import { create } from 'zustand';
import { getJob, isFinished, listSuite, makeDbAdminLogin, requestErrorMessage, setSuiteDbAdmin, type DbAdminLogin, type SuiteId } from '@/api';

interface DbAdminState {
  /** Per app slug: the switch is offered, and on. Absent until the first read. */
  apps: Record<string, { available: boolean; on: boolean; managed: boolean } | undefined>;
  /** Per app slug: the sign-in just made, shown once. Memory only. */
  logins: Record<string, DbAdminLogin | undefined>;
  /** The app whose change is running. */
  busy: string | null;
  errors: Record<string, string | undefined>;
  load: () => Promise<void>;
  set: (id: SuiteId, on: boolean) => Promise<void>;
  /** Makes (and shows) a new password for the app's database admin. */
  newLogin: (id: SuiteId) => Promise<void>;
  /** Forgets the shown sign-in. */
  forget: (id: string) => void;
}

const POLL_MS = 800;
const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export const useDbAdminStore = create<DbAdminState>()((set, get) => ({
  apps: {},
  logins: {},
  busy: null,
  errors: {},

  load: async () => {
    try {
      const list = await listSuite();
      set({ apps: Object.fromEntries(list.map((a) => [a.id, { available: a.dbAdminAvailable, on: a.dbAdmin, managed: a.managed === true }])) });
    } catch {
      // The switch stays hidden: the panel does not depend on it.
    }
  },

  set: async (id, on) => {
    const fail = (message: string) => set((s) => ({ errors: { ...s.errors, [id]: message } }));
    set((s) => ({ busy: id, errors: { ...s.errors, [id]: '' }, logins: { ...s.logins, [id]: undefined } }));
    try {
      let job = await getJob(await setSuiteDbAdmin(id, on));
      while (!isFinished(job)) {
        await sleep(POLL_MS);
        job = await getJob(job.id);
      }
      if (job.status !== 'succeeded') fail(job.error || 'Yard could not restart the app.');
      else if (on) {
        await get().load();
        if (get().apps[id]?.managed) await get().newLogin(id);
      }
    } catch (reason) {
      fail(requestErrorMessage(reason, 'Yard could not change database admin.'));
    }
    await get().load();
    set({ busy: null });
  },

  newLogin: async (id) => {
    set((s) => ({ errors: { ...s.errors, [id]: '' } }));
    try {
      const login = await makeDbAdminLogin(id);
      set((s) => ({ logins: { ...s.logins, [id]: login } }));
    } catch (reason) {
      set((s) => ({ errors: { ...s.errors, [id]: requestErrorMessage(reason, 'Yard could not make the database admin sign-in.') } }));
    }
  },

  forget: (id) => set((s) => ({ logins: { ...s.logins, [id]: undefined } })),
}));
