/**
 * @file graphicsStore.ts
 * @description The server's graphics card (docs/api/graphics.md): its status, the setup that was started, and which of its dialogs is open (what a setup installs, its log, the restart). Host › Compass and Host › Hardware show the same card, so both open the same dialogs.
 * Used by: features/host/graphics.
 */
import { create } from 'zustand';
import { getGraphics, requestErrorMessage, setUpGraphics, type GraphicsStatus } from '@/api';

type GraphicsDialog = 'setup' | 'log' | 'restart';

interface GraphicsStoreState {
  status: GraphicsStatus | null;
  dialog: GraphicsDialog | null;
  /** The setup whose log is shown: the one started here, or the one the status names. */
  jobId: string | null;
  load: () => Promise<void>;
  open: (dialog: GraphicsDialog) => void;
  close: () => void;
  /** Starts the setup and shows its log. Resolves with the problem in words, or null. */
  setUp: () => Promise<string | null>;
}

/** A setup is queued or running. */
export function isSettingUp(status: GraphicsStatus | null): boolean {
  return status?.job?.status === 'queued' || status?.job?.status === 'running';
}

export const useGraphicsStore = create<GraphicsStoreState>()((set, get) => ({
  status: null,
  dialog: null,
  jobId: null,

  // A read that fails keeps what is shown: the pages around it say when Yard cannot be reached.
  load: async () => {
    try {
      set({ status: await getGraphics() });
    } catch {
      /* the next read tries again */
    }
  },

  open: (dialog) => set((s) => ({ dialog, jobId: dialog === 'log' ? (s.status?.job?.id ?? s.jobId) : s.jobId })),
  close: () => {
    set({ dialog: null });
    void get().load();
  },

  setUp: async () => {
    try {
      const { job } = await setUpGraphics();
      set({ dialog: 'log', jobId: job.id });
      void get().load();
      return null;
    } catch (error) {
      void get().load();
      return requestErrorMessage(error, 'Yard could not start the setup.');
    }
  },
}));
