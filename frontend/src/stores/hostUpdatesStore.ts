/**
 * @file hostUpdatesStore.ts
 * @description Host updates (docs/api/host-updates.md): the stored state, the job a person started (check, install, restart, Docker update) so a dialog can follow it, and settings changes. While a host job or a Docker update runs the page polls; if Yard goes away (the engine restarting stops Yard's own container, a restart stops the server) the reads fail without an answer, `offline` is set and polling goes on until Yard answers again, so the page recovers without a reload.
 * Used by: the Host updates page.
 */
import { create } from 'zustand';
import { checkHostUpdates, getDockerUpdate, getHostUpdates, installHostUpdates, requestErrorMessage, restartHost, saveHostUpdateSettings, scheduleHostInstall, startDockerUpdate, statusOf, type HostJobStarted, type HostSettingsPatch, type HostUpdates } from '@/api';

export type HostJobKind = 'check' | 'install' | 'restart' | 'docker';

export interface HostRun {
  kind: HostJobKind;
  jobId: string;
}

interface HostUpdatesState {
  data: HostUpdates | null;
  error: string | null;
  actionError: string | null;
  /** True while reads fail because Yard cannot be reached. */
  offline: boolean;
  run: HostRun | null;
  load: () => Promise<void>;
  /** Re-reads the Docker update state only (cheaper while it runs). */
  loadDocker: () => Promise<void>;
  start: (kind: Exclude<HostJobKind, 'restart'>) => Promise<boolean>;
  restart: (confirm: string, warnShares: boolean) => Promise<boolean>;
  saveSettings: (patch: HostSettingsPatch) => Promise<void>;
  schedule: (at: string | null) => Promise<void>;
  closeRun: () => void;
}

/** No answer at all (status 0, or a gateway answering for it) means Yard is down or restarting; an answer with a status is a real error. */
function unreachable(error: unknown): boolean {
  return [0, 502, 503, 504].includes(statusOf(error));
}

export const useHostUpdatesStore = create<HostUpdatesState>()((set, get) => ({
  data: null,
  error: null,
  actionError: null,
  offline: false,
  run: null,

  load: async () => {
    try {
      const data = await getHostUpdates();
      set({ data, error: null, offline: false });
    } catch (error) {
      const down = unreachable(error);
      set({ offline: down, error: down ? null : requestErrorMessage(error, 'Yard could not read the host updates.') });
    }
  },

  loadDocker: async () => {
    try {
      const docker = await getDockerUpdate();
      set((s) => ({ offline: false, data: s.data ? { ...s.data, docker } : s.data }));
    } catch (error) {
      if (unreachable(error)) set({ offline: true });
    }
  },

  start: async (kind) => {
    set({ actionError: null });
    try {
      const started: HostJobStarted = await (kind === 'check' ? checkHostUpdates() : kind === 'install' ? installHostUpdates() : startDockerUpdate());
      set({ run: { kind, jobId: started.jobId } });
      return true;
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not start this.') });
      return false;
    }
  },

  restart: async (confirm, warnShares) => {
    set({ actionError: null });
    try {
      const started = await restartHost(confirm, warnShares);
      set({ run: { kind: 'restart', jobId: started.jobId } });
      return true;
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not restart the server.') });
      return false;
    }
  },

  saveSettings: async (patch) => {
    set({ actionError: null });
    try {
      const saved = await saveHostUpdateSettings(patch);
      set((s) => ({ data: s.data ? { ...s.data, settings: saved.settings } : s.data }));
      // Turning automatic updates on or off runs a job that writes the file; the page reads again.
      if (saved.jobId) void get().load();
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not save the setting.') });
    }
  },

  schedule: async (at) => {
    set({ actionError: null });
    try {
      const settings = await scheduleHostInstall(at);
      set((s) => ({ data: s.data ? { ...s.data, settings } : s.data }));
    } catch (error) {
      set({ actionError: requestErrorMessage(error, 'Yard could not set the schedule.') });
    }
  },

  closeRun: () => {
    set({ run: null });
    void get().load();
  },
}));
