/**
 * @file updatesStore.ts
 * @description Update checks, History and the update or rollback an app is running (docs/api/updates.md), and the routes that give apps their names. `start` and `rollback` remember the job under the app's slug so the screen can follow it; when the job ends the app's update state, History and detail are read again, so the result (updated, rolled back, failed) shows without a reload.
 * Used by: App detail's updates and History, the Apps page and the Apps pane's counts.
 */
import { create } from 'zustand';
import { checkUpdates, getHistory, getJob, getNetworkStatus, isFinished, getUpdateState, listAppRoutes, listUpdates, requestErrorMessage, setUpdatePolicy, skipUpdate, startRollback, startUpdate, type AppRoute, type HistoryRun, type UpdatePolicy, type UpdateState } from '@/api';
import { useAppsStore } from './appsStore';

export interface UpdateRun {
  kind: 'update' | 'rollback';
  jobId: string | null;
  /** Set when the request itself failed (no job started). */
  error: string | null;
}

/** What decides whether a name can be reached: the proxy runs, and `.local` names are published on the network. */
export interface NamesState {
  proxyRunning: boolean;
  namesReady: boolean;
}

interface UpdatesState {
  states: Record<string, UpdateState | undefined>;
  history: Record<string, HistoryRun[] | undefined>;
  historyError: Record<string, string | undefined>;
  runs: Record<string, UpdateRun | undefined>;
  checking: Record<string, boolean | undefined>;
  checkError: Record<string, string | undefined>;
  /** Apps "Update all" has not started yet, in order; empty when no such run is going. */
  queue: string[];
  /** Why the last "Update all" stopped before its end, or null. */
  allStopped: string | null;
  /** Routes by app slug, or null before they were read. */
  routes: Record<string, AppRoute[]> | null;
  /** Whether the proxy runs and `.local` names are published; null until read. */
  names: NamesState | null;
  /** Reads the update state of every app checked at least once. */
  loadAll: () => Promise<void>;
  /** Set when loadAll failed. */
  allError: string | null;
  loadState: (slug: string) => Promise<void>;
  loadHistory: (slug: string) => Promise<void>;
  loadRoutes: () => Promise<void>;
  /** Checks one app, or every app when no slug is given. */
  check: (slug?: string) => Promise<void>;
  setPolicy: (slug: string, policy: UpdatePolicy) => Promise<string | null>;
  /** Skips (or brings back) the update the app shows; null when it worked, else the message. */
  skip: (slug: string, skip: boolean) => Promise<string | null>;
  /** Starts the update; `major` also takes the newer major version. */
  start: (slug: string, major?: boolean) => Promise<void>;
  /** Updates the apps one after the other in the order given, and stops at the first that fails so nothing else changes while a person looks. */
  updateAll: (slugs: readonly string[], poll?: number) => Promise<void>;
  rollback: (slug: string, version: string, restoreData?: boolean) => Promise<void>;
  /** Called when the run's job ended: reads everything the run changed. */
  finishRun: (slug: string) => Promise<void>;
  clearRun: (slug: string) => void;
}

export function groupRoutes(routes: readonly AppRoute[]): Record<string, AppRoute[]> {
  const out: Record<string, AppRoute[]> = {};
  for (const route of routes) if (route.app) (out[route.app] ??= []).push(route);
  return out;
}

export const useUpdatesStore = create<UpdatesState>()((set, get) => ({
  queue: [],
  allStopped: null,
  states: {},
  history: {},
  historyError: {},
  runs: {},
  checking: {},
  checkError: {},
  routes: null,
  names: null,
  allError: null,

  loadAll: async () => {
    try {
      const result = await listUpdates();
      set((s) => {
        const states = { ...s.states };
        for (const state of result.apps) states[state.slug] = state;
        return { states, allError: null };
      });
    } catch (error) {
      set({ allError: requestErrorMessage(error, 'Yard could not read the update checks.') });
    }
  },

  loadState: async (slug) => {
    try {
      const state = await getUpdateState(slug);
      set((s) => ({ states: { ...s.states, [slug]: state } }));
    } catch {
      // The panel then shows no update information; the app itself still works.
    }
  },

  loadHistory: async (slug) => {
    try {
      const runs = await getHistory(slug);
      set((s) => ({ history: { ...s.history, [slug]: runs }, historyError: { ...s.historyError, [slug]: undefined } }));
    } catch (error) {
      set((s) => ({ historyError: { ...s.historyError, [slug]: requestErrorMessage(error, 'Yard could not read the history of this app.') } }));
    }
  },

  loadRoutes: async () => {
    try {
      const [list, status] = await Promise.all([listAppRoutes(), getNetworkStatus().catch(() => null)]);
      set({
        routes: groupRoutes(list.routes),
        names: status ? { proxyRunning: status.proxyRunning, namesReady: status.namesSetup.state === 'ready' } : null,
      });
    } catch {
      // No routes service (or not signed in): apps keep showing their ports.
      set((s) => ({ routes: s.routes ?? {} }));
    }
  },

  check: async (slug) => {
    const key = slug ?? '*';
    set((s) => ({ checking: { ...s.checking, [key]: true }, checkError: { ...s.checkError, [key]: undefined } }));
    try {
      const result = await checkUpdates(slug);
      set((s) => {
        const states = { ...s.states };
        for (const state of result.apps) states[state.slug] = state;
        return { states };
      });
      void useAppsStore.getState().loadList();
      if (slug) void useAppsStore.getState().loadApp(slug);
    } catch (error) {
      set((s) => ({ checkError: { ...s.checkError, [key]: requestErrorMessage(error, 'Yard could not check for updates.') } }));
    } finally {
      set((s) => ({ checking: { ...s.checking, [key]: false } }));
    }
  },

  setPolicy: async (slug, policy) => {
    try {
      const state = await setUpdatePolicy(slug, policy);
      set((s) => ({ states: { ...s.states, [slug]: state } }));
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not save the update policy.');
    }
  },

  skip: async (slug, skip) => {
    try {
      const state = await skipUpdate(slug, skip);
      set((s) => ({ states: { ...s.states, [slug]: state } }));
      void useAppsStore.getState().loadList();
      void useAppsStore.getState().loadApp(slug);
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not save the skipped version.');
    }
  },

  start: async (slug, major = false) => {
    set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'update', jobId: null, error: null } } }));
    try {
      const started = await startUpdate(slug, major);
      set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'update', jobId: started.jobId, error: null } } }));
    } catch (error) {
      set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'update', jobId: null, error: requestErrorMessage(error, 'Yard could not start the update.') } } }));
    }
  },

  updateAll: async (slugs, poll = 1500) => {
    set({ queue: [...slugs], allStopped: null });
    for (const [index, slug] of slugs.entries()) {
      set((s) => ({ queue: s.queue.filter((q) => q !== slug) }));
      await get().start(slug);
      const run = get().runs[slug];
      let ok = Boolean(run?.jobId) && !run?.error;
      if (ok && run?.jobId) {
        for (;;) {
          try {
            const job = await getJob(run.jobId);
            if (isFinished(job)) {
              ok = job.status === 'succeeded';
              break;
            }
          } catch {
            // The job's state could not be read this time; ask again.
          }
          await new Promise((resolve) => setTimeout(resolve, poll));
        }
      }
      if (!ok) {
        const rest = slugs.length - index - 1;
        set({ queue: [], allStopped: `${slug} did not update, so Yard stopped${rest ? ` and left the other ${rest === 1 ? 'app' : `${rest} apps`} alone` : ''}. Open ${slug} to see why.` });
        return;
      }
    }
  },

  rollback: async (slug, version, restoreData = false) => {
    set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'rollback', jobId: null, error: null } } }));
    try {
      const started = await startRollback(slug, version, restoreData);
      set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'rollback', jobId: started.jobId, error: null } } }));
    } catch (error) {
      set((s) => ({ runs: { ...s.runs, [slug]: { kind: 'rollback', jobId: null, error: requestErrorMessage(error, 'Yard could not start the rollback.') } } }));
    }
  },

  finishRun: async (slug) => {
    await Promise.all([get().loadState(slug), get().loadHistory(slug), useAppsStore.getState().loadApp(slug)]);
    void useAppsStore.getState().loadList();
  },

  clearRun: (slug) => {
    set((s) => {
      const runs = { ...s.runs };
      delete runs[slug];
      return { runs };
    });
  },
}));
