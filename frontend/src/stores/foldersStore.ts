/**
 * @file foldersStore.ts
 * @description Folders and the usage view: the list, the usage of disks, folders and apps, a folder's size history, and creating, renaming and removing folders. Usage is measured in the background on the server; `measure` asks for a fresh run.
 * Used by: the Folders and Usage screens and the Storage pane's counts.
 */
import { create } from 'zustand';
import {
  createFolder,
  deleteFolder,
  getFolderHistory,
  getUsage,
  listFolders,
  measureUsage,
  renameFolder,
  requestErrorMessage,
  type Folder,
  type FolderInput,
  type UsageView,
} from '@/api';
import { useStorageMapStore } from './storageMapStore';

interface FoldersState {
  folders: Folder[] | null;
  usage: UsageView | null;
  /** Size history by folder id, 30 days. */
  history: Record<string, [number, number][] | undefined>;
  error: string | null;
  load: () => Promise<void>;
  loadUsage: () => Promise<void>;
  loadHistory: (id: string) => Promise<void>;
  measure: () => Promise<void>;
  /** Throw the request error for the dialog to show. */
  create: (input: FolderInput) => Promise<void>;
  rename: (id: string, name: string) => Promise<void>;
  remove: (id: string) => Promise<void>;
}

export const useFoldersStore = create<FoldersState>()((set, get) => ({
  folders: null,
  usage: null,
  history: {},
  error: null,

  load: async () => {
    try {
      set({ folders: await listFolders(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the folders.') });
    }
  },

  loadUsage: async () => {
    try {
      set({ usage: await getUsage(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the usage.') });
    }
  },

  loadHistory: async (id) => {
    try {
      const h = await getFolderHistory(id, '30d');
      set((s) => ({ history: { ...s.history, [id]: h.points } }));
    } catch {
      set((s) => ({ history: { ...s.history, [id]: [] } }));
    }
  },

  measure: async () => {
    try {
      await measureUsage();
      set((s) => (s.usage ? { usage: { ...s.usage, measuring: true } } : s));
      // The walk takes a while on a big library; look again a few times.
      for (const wait of [3000, 8000, 20000]) {
        await new Promise((resolve) => setTimeout(resolve, wait));
        await get().loadUsage();
        if (!get().usage?.measuring) break;
      }
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not start measuring.') });
    }
  },

  create: async (input) => {
    await createFolder(input);
    await Promise.all([get().load(), get().loadUsage(), useStorageMapStore.getState().load()]);
  },
  rename: async (id, name) => {
    await renameFolder(id, name);
    await Promise.all([get().load(), get().loadUsage(), useStorageMapStore.getState().load()]);
  },
  remove: async (id) => {
    await deleteFolder(id);
    await Promise.all([get().load(), get().loadUsage(), useStorageMapStore.getState().load()]);
  },
}));
