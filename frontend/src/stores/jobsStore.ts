/**
 * @file jobsStore.ts
 * @description Jobs the screen follows: each job's latest record (read once, then kept current by the `jobs/<id>` topic) and the app actions in flight. `runAction` starts start, stop, restart or recreate on an app and remembers the job under the app's slug, so the buttons can show "Stopping…" and say how it ended; the entry clears when the person dismisses it or the job succeeds.
 * Used by: the deploy progress view, the app actions and the remove dialog.
 */
import { create } from 'zustand';
import { getJob, isFinished, requestErrorMessage, runAppAction, type AppAction, type Job } from '@/api';

export interface ActionRun {
  action: AppAction;
  jobId: string | null;
  /** Set when the request itself failed (no job started). */
  error: string | null;
}

interface JobsState {
  jobs: Record<string, Job | undefined>;
  /** App actions in flight or failed, by app slug. */
  actions: Record<string, ActionRun | undefined>;
  loadJob: (id: string) => Promise<Job | null>;
  applyJob: (job: Job) => void;
  runAction: (slug: string, action: AppAction) => Promise<void>;
  clearAction: (slug: string) => void;
}

export const useJobsStore = create<JobsState>()((set, get) => ({
  jobs: {},
  actions: {},

  loadJob: async (id) => {
    try {
      const job = await getJob(id);
      get().applyJob(job);
      return job;
    } catch {
      return null;
    }
  },

  applyJob: (job) => {
    set((s) => {
      const known = s.jobs[job.id];
      // A late topic message must not move a finished job back to running.
      if (known && isFinished(known) && !isFinished(job)) return s;
      const actions = { ...s.actions };
      for (const [slug, run] of Object.entries(actions)) {
        if (run?.jobId === job.id && job.status === 'succeeded') delete actions[slug];
      }
      return { jobs: { ...s.jobs, [job.id]: job }, actions };
    });
  },

  runAction: async (slug, action) => {
    set((s) => ({ actions: { ...s.actions, [slug]: { action, jobId: null, error: null } } }));
    try {
      const started = await runAppAction(slug, action);
      set((s) => ({ actions: { ...s.actions, [slug]: { action, jobId: started.jobId, error: null } } }));
      await get().loadJob(started.jobId);
    } catch (error) {
      set((s) => ({ actions: { ...s.actions, [slug]: { action, jobId: null, error: requestErrorMessage(error, `Yard could not ${action} this app.`) } } }));
    }
  },

  clearAction: (slug) => {
    set((s) => {
      const actions = { ...s.actions };
      delete actions[slug];
      return { actions };
    });
  },
}));
