/**
 * @file backupsStore.ts
 * @description Backups as the Backups page and the Overview card show them: the overview (destinations, jobs with status, the recovery key notice), coverage, and the runs of the job whose history is open. The stored size of a destination over time. Changes (save, remove, run now, stop, ignore) reload what they touched. Every failure keeps the server's own sentence.
 * Used by: the Backups screens and the Overview Backups card.
 */
import { create } from 'zustand';
import {
  cancelJob,
  getBackups,
  getCoverage,
  getDestinationHistory,
  ignoreCoverage,
  listBackupDisks,
  listRuns,
  removeDestination,
  removeJob,
  requestErrorMessage,
  runJob,
  saveDestination,
  saveJob,
  startAgainDestination,
  startCheck,
  testDestination,
  type BackupDisk,
  type BackupsOverview,
  type Coverage,
  type DestinationInput,
  type JobInput,
  type RunView,
} from '@/api';

interface BackupsState {
  overview: BackupsOverview | null;
  coverage: Coverage | null;
  disks: BackupDisk[];
  runs: Record<string, RunView[] | undefined>;
  /** Stored size over time by destination id, 30 days. */
  history: Record<string, [number, number][] | undefined>;
  error: string | null;
  load: () => Promise<void>;
  loadCoverage: () => Promise<void>;
  loadDisks: () => Promise<void>;
  loadRuns: (jobId: string) => Promise<void>;
  loadHistory: (destinationId: string) => Promise<void>;
  clearError: () => void;
  /** Resolves to null on success, or the sentence to show in the editor. */
  saveJob: (input: JobInput, id?: string) => Promise<string | null>;
  removeJob: (id: string) => Promise<string | null>;
  /** The job record to follow, or null (the error is in `error`). */
  runNow: (id: string, destinations?: string[]) => Promise<string | null>;
  /** Stops a queued or running run, given its job record (`status.jobId`); a failure lands in `error`. */
  stopRun: (jobId: string) => Promise<void>;
  saveDestination: (input: DestinationInput, id?: string) => Promise<string | null>;
  testDestination: (id: string) => Promise<void>;
  /** Makes new backups where a destination's were deleted; null when it worked, else the reason. */
  startAgain: (id: string) => Promise<string | null>;
  removeDestination: (id: string) => Promise<string | null>;
  check: (id: string, subset: number) => Promise<string | null>;
  ignore: (kind: 'app' | 'folder', ref: string, ignore: boolean) => Promise<void>;
  /** A realtime `backups` message: reloads what it names, after a short pause so a burst of messages is one read. */
  applyEvent: (event: BackupEvent) => void;
}

/** What the `backups` realtime topic sends. */
export interface BackupEvent {
  kind: 'run' | 'job' | 'destination';
  id: string;
  jobId: string;
  status: string;
}

export const LIVE_DEBOUNCE_MS = 400;

export const useBackupsStore = create<BackupsState>()((set, get) => {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let coverage = false;
  const reload = async () => {
    await Promise.all([get().load(), get().loadCoverage()]);
  };
  return {
    overview: null,
    coverage: null,
    disks: [],
    runs: {},
    history: {},
    error: null,

    load: async () => {
      try {
        set({ overview: await getBackups(), error: null });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read the backups.') });
      }
    },

    loadHistory: async (id) => {
      try {
        const h = await getDestinationHistory(id, '30d');
        set((s) => ({ history: { ...s.history, [id]: h.points } }));
      } catch {
        set((s) => ({ history: { ...s.history, [id]: [] } }));
      }
    },

    loadCoverage: async () => {
      try {
        set({ coverage: await getCoverage() });
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not check what is backed up.') });
      }
    },

    loadDisks: async () => {
      try {
        set({ disks: await listBackupDisks() });
      } catch {
        set({ disks: [] });
      }
    },

    loadRuns: async (jobId) => {
      try {
        const runs = await listRuns(jobId);
        set((s) => ({ runs: { ...s.runs, [jobId]: runs } }));
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not read the runs of this backup.') });
      }
    },

    clearError: () => set({ error: null }),

    saveJob: async (input, id) => {
      try {
        await saveJob(input, id);
        await reload();
        return null;
      } catch (error) {
        return requestErrorMessage(error, 'Yard could not save this backup.');
      }
    },

    removeJob: async (id) => {
      try {
        await removeJob(id);
        await reload();
        return null;
      } catch (error) {
        return requestErrorMessage(error, 'Yard could not delete this backup.');
      }
    },

    runNow: async (id, destinations) => {
      try {
        const { jobId } = await runJob(id, destinations);
        void get().load();
        return jobId;
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not start this backup.') });
        return null;
      }
    },

    stopRun: async (jobId) => {
      try {
        await cancelJob(jobId);
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not stop this backup.') });
      }
      void get().load();
    },

    saveDestination: async (input, id) => {
      try {
        await saveDestination(input, id);
        await reload();
        return null;
      } catch (error) {
        return requestErrorMessage(error, 'Yard could not reach this destination.');
      }
    },

    testDestination: async (id) => {
      try {
        await testDestination(id);
        set({ error: null });
        // The test answers only that it worked; what it found (a gone mark set or cleared) is in the destination.
        void get().load();
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not test this destination.') });
        void get().load();
      }
    },

    startAgain: async (id) => {
      try {
        const updated = await startAgainDestination(id);
        set((s) => (s.overview ? { overview: { ...s.overview, destinations: s.overview.destinations.map((d) => (d.id === updated.id ? { ...updated, jobs: d.jobs } : d)) } } : {}));
        return null;
      } catch (error) {
        void get().load();
        return requestErrorMessage(error, 'Yard could not start the backups again.');
      }
    },

    removeDestination: async (id) => {
      try {
        await removeDestination(id);
        await reload();
        return null;
      } catch (error) {
        return requestErrorMessage(error, 'Yard could not remove this destination.');
      }
    },

    check: async (id, subset) => {
      try {
        const { jobId } = await startCheck(id, subset);
        return jobId;
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not start the check.') });
        return null;
      }
    },

    ignore: async (kind, ref, ignoreIt) => {
      try {
        set({ coverage: await ignoreCoverage(kind, ref, ignoreIt) });
        void get().load();
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not save that.') });
      }
    },

    applyEvent: (event) => {
      if (event.kind !== 'run') coverage = true;
      clearTimeout(timer);
      timer = setTimeout(() => {
        const withCoverage = coverage;
        coverage = false;
        void get().load();
        if (withCoverage) void get().loadCoverage();
        // The message names a run id and a job id the page cannot always tell apart, so every history already open is read again; there are few.
        for (const id of Object.keys(get().runs)) void get().loadRuns(id);
      }, LIVE_DEBOUNCE_MS);
    },
  };
});
