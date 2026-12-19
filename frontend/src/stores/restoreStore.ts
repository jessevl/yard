/**
 * @file restoreStore.ts
 * @description The restore panel's state: the restore points of one source at one destination, the folder being browsed inside the chosen point, and the job a restore started. Nothing here changes the box except `restoreApp` and `restoreFiles`, which the panel calls only after the typed confirmation.
 * Used by: the Backups restore panel.
 */
import { create } from 'zustand';
import { browseRestorePoint, listRestorePoints, recoverRestart, requestErrorMessage, restoreApp, restoreEverything, restoreFiles, restoreSettings, type RestoreFile, type RestorePoint } from '@/api';
import { useDownloadStore } from './downloadStore';

interface RestoreState {
  points: RestorePoint[] | null;
  /** Every restore point of one destination (any source), to list what it holds; null while reading. */
  held: RestorePoint[] | null;
  /** The destination `held` was read from, so a stale list is never shown for another. */
  heldFor: string;
  /** The browsed folder ('' is the restore point's top). */
  dir: string;
  files: RestoreFile[] | null;
  error: string | null;
  loadPoints: (destination: string, source: string) => Promise<void>;
  /** Reads what a destination holds, whichever backup wrote it. */
  loadHeld: (destination: string) => Promise<void>;
  browse: (destination: string, snapshot: string, dir?: string) => Promise<void>;
  reset: () => void;
  /** Resolve to the job to follow, or null (the error is in `error`). */
  restoreApp: (destination: string, snapshot: string, app: string, confirm: string) => Promise<string | null>;
  restoreFiles: (destination: string, snapshot: string, paths: string[], opts: { target?: string; confirm?: string }) => Promise<string | null>;
  /** Stages Yard's settings from a restore point; resolves to whether Yard can restart itself, or null (the error is in `error`). */
  restoreSettings: (destination: string, snapshot: string, confirm: string) => Promise<{ canRestart: boolean } | null>;
  /** Starts the restore of the chosen parts of one run; resolves to the job and whether a restart follows, or null. */
  restoreEverything: (destination: string, run: string, parts: string[], confirm: string) => Promise<{ jobId: string; restartRequired: boolean } | null>;
  /** Asks Yard to restart so staged settings apply; true when it accepted. */
  restartYard: () => Promise<boolean>;
  /** Saves a file, or a folder as a zip, through the browser. */
  download: (destination: string, snapshot: string, path: string) => Promise<boolean>;
}

export const useRestoreStore = create<RestoreState>()((set) => ({
  points: null,
  held: null,
  heldFor: '',
  dir: '',
  files: null,
  error: null,

  loadPoints: async (destination, source) => {
    set({ points: null, files: null, dir: '', error: null });
    try {
      set({ points: await listRestorePoints(destination, source) });
    } catch (error) {
      set({ points: [], error: requestErrorMessage(error, 'Yard could not read the restore points.') });
    }
  },

  loadHeld: async (destination) => {
    set({ held: null, heldFor: destination, error: null });
    try {
      set({ held: await listRestorePoints(destination) });
    } catch (error) {
      set({ held: [], error: requestErrorMessage(error, 'Yard could not read what this destination holds.') });
    }
  },

  browse: async (destination, snapshot, dir) => {
    set({ files: null, dir: dir ?? '', error: null });
    try {
      set({ files: await browseRestorePoint(destination, snapshot, dir) });
    } catch (error) {
      set({ files: [], error: requestErrorMessage(error, 'Yard could not list the files of this restore point.') });
    }
  },

  reset: () => set({ points: null, files: null, dir: '', error: null }),

  restoreApp: async (destination, snapshot, app, confirm) => {
    try {
      set({ error: null });
      return (await restoreApp({ destination, snapshot, app, confirm })).jobId;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not start the restore.') });
      return null;
    }
  },

  restoreFiles: async (destination, snapshot, paths, opts) => {
    try {
      set({ error: null });
      return (await restoreFiles({ destination, snapshot, paths, ...opts })).jobId;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not start the restore.') });
      return null;
    }
  },

  restoreSettings: async (destination, snapshot, confirm) => {
    try {
      set({ error: null });
      const { canRestart } = await restoreSettings({ destination, snapshot, confirm });
      return { canRestart };
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not put the settings back.') });
      return null;
    }
  },

  restoreEverything: async (destination, run, parts, confirm) => {
    try {
      set({ error: null });
      return await restoreEverything({ destination, run, parts, confirm });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not start the restore.') });
      return null;
    }
  },

  restartYard: async () => {
    try {
      set({ error: null });
      await recoverRestart();
      return true;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not restart.') });
      return false;
    }
  },

  // The browser saves it; Yard only finds it and hands over a one-time link.
  download: (destination, snapshot, path) => useDownloadStore.getState().start({ destination, snapshot, path }),
}));
