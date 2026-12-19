/**
 * @file downloadStore.ts
 * @description A download from a restore point, from the click to the browser taking over: while Yard finds the
 * file or folder in the backup (which can take a minute on cloud storage) it is "finding"; once the one-time link is
 * handed to the browser it is "started", and the browser's own downloads show the progress. One at a time.
 * Used by: restoreStore, restoreNamesStore and DownloadStatus.
 */
import { create } from 'zustand';
import { openDownload, prepareDownload, requestErrorMessage, type DownloadRequest } from '@/api';

export type DownloadState = { phase: 'finding'; name: string; since: number } | { phase: 'started'; name: string; size: number; folder: boolean };

interface DownloadStore {
  current: DownloadState | null;
  error: string | null;
  start: (req: DownloadRequest) => Promise<boolean>;
  clear: () => void;
}

export const useDownloadStore = create<DownloadStore>()((set) => ({
  current: null,
  error: null,
  start: async (req) => {
    set({ current: { phase: 'finding', name: req.path.split('/').filter(Boolean).pop() ?? req.path, since: Date.now() }, error: null });
    try {
      const ticket = await prepareDownload(req);
      openDownload(ticket.url);
      set({ current: { phase: 'started', name: ticket.name, size: ticket.size, folder: ticket.folder } });
      return true;
    } catch (error) {
      set({ current: null, error: requestErrorMessage(error, 'Yard could not prepare this download.') });
      return false;
    }
  },
  clear: () => set({ current: null, error: null }),
}));
