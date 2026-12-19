/**
 * @file restoreNamesStore.ts
 * @description The restore panel's view by name: whether the chosen restore point has its files' real names, the workspace, folder and trash switch being browsed, the entries ticked, and the download and restore requests. Reading changes nothing; `restore` runs only after the person gave a folder.
 * Used by: the Backups restore panel (NamesBrowser, NamesActions).
 */
import { create } from 'zustand';
import { getNames, listNames, requestErrorMessage, restoreIntoApp, restoreNames, type NameEntry, type NamesAnswer } from '@/api';
import { useDownloadStore } from './downloadStore';

interface NamesState {
  /** Null while it is being asked; set once per restore point. */
  names: NamesAnswer | null;
  /** The restore point `names` and the entries belong to, so a stale answer is never shown for another. */
  key: string;
  workspace: string;
  dir: string;
  trash: boolean;
  entries: NameEntry[] | null;
  total: number;
  truncated: boolean;
  /** Paths (inside the workspace) that are ticked. */
  chosen: string[];
  error: string | null;
  load: (destination: string, snapshot: string) => Promise<void>;
  setWorkspace: (destination: string, snapshot: string, workspace: string) => Promise<void>;
  setTrash: (destination: string, snapshot: string, trash: boolean) => Promise<void>;
  open: (destination: string, snapshot: string, dir: string) => Promise<void>;
  toggle: (path: string) => void;
  clearChosen: () => void;
  reset: () => void;
  download: (destination: string, snapshot: string, path: string) => Promise<boolean>;
  /** Resolves to the job to follow, or null (the error is in `error`). */
  restore: (destination: string, snapshot: string, target: string, appName?: string) => Promise<string | null>;
  /** Puts the chosen files straight back into the app; resolves to the job to follow, or null. */
  restoreInto: (destination: string, snapshot: string) => Promise<string | null>;
}

const EMPTY = { entries: null, total: 0, truncated: false, chosen: [] as string[], error: null };

export const useRestoreNamesStore = create<NamesState>()((set, get) => {
  const read = async (destination: string, snapshot: string, workspace: string, dir: string, trash: boolean) => {
    const key = `${destination}/${snapshot}`;
    set({ workspace, dir, trash, ...EMPTY });
    try {
      const list = await listNames(destination, snapshot, { workspace, dir, trash });
      if (get().key === key && get().workspace === workspace && get().dir === dir && get().trash === trash) set({ entries: list.entries, total: list.total, truncated: list.truncated });
    } catch (error) {
      set({ entries: [], error: requestErrorMessage(error, 'Yard could not list the files of this restore point.') });
    }
  };
  return {
    names: null,
    key: '',
    workspace: '',
    dir: '',
    trash: false,
    ...EMPTY,

    load: async (destination, snapshot) => {
      const key = `${destination}/${snapshot}`;
      set({ names: null, key, workspace: '', dir: '', trash: false, ...EMPTY });
      try {
        const names = await getNames(destination, snapshot);
        if (get().key !== key) return;
        set({ names });
        if (names.available && names.workspaces[0]) await read(destination, snapshot, names.workspaces[0].id, '', false);
      } catch (error) {
        // Names are an extra: when they cannot be read the stored files are still there to browse.
        if (get().key === key) set({ names: { available: false, workspaces: [] }, error: requestErrorMessage(error, 'Yard could not read the file names of this restore point.') });
      }
    },
    setWorkspace: (destination, snapshot, workspace) => read(destination, snapshot, workspace, '', false),
    setTrash: (destination, snapshot, trash) => read(destination, snapshot, get().workspace, '', trash),
    open: (destination, snapshot, dir) => read(destination, snapshot, get().workspace, dir, get().trash),
    toggle: (path) => set((s) => ({ chosen: s.chosen.includes(path) ? s.chosen.filter((p) => p !== path) : [...s.chosen, path] })),
    clearChosen: () => set({ chosen: [] }),
    reset: () => set({ names: null, key: '', workspace: '', dir: '', trash: false, ...EMPTY }),

    // The browser saves it; Yard only finds it and hands over a one-time link.
    download: (destination, snapshot, path) => useDownloadStore.getState().start({ destination, snapshot, path, names: true, workspace: get().workspace, trash: get().trash }),


    restore: async (destination, snapshot, target, appName) => {
      try {
        set({ error: null });
        const { workspace, trash, chosen } = get();
        return (await restoreNames({ destination, snapshot, workspace, paths: chosen, trash, target, appName })).jobId;
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not start the restore.') });
        return null;
      }
    },

    restoreInto: async (destination, snapshot) => {
      try {
        set({ error: null });
        const { workspace, trash, chosen } = get();
        return (await restoreIntoApp({ destination, snapshot, workspace, paths: chosen, trash })).jobId;
      } catch (error) {
        set({ error: requestErrorMessage(error, 'Yard could not start putting the files back.') });
        return null;
      }
    },
  };
});
