/**
 * @file mediaStore.ts
 * @description The media stack's screen state: which apps are ticked on the Pre-built page (overrides of the defaults, so a reload of the list never undoes a choice), the setup Yard started (its jobs and the Connect job, so the progress list outlives the sheet), and each media app's own read (user name, masked key, links).
 * Used by: the Media group, the media setup sheet and the media panel.
 */
import { create } from 'zustand';
import { getMediaApp, requestErrorMessage, setupMedia, type MediaApp, type MediaSetupRequest, type MediaSetupStarted } from '@/api';

interface MediaState {
  /** Explicit choices only; an app not in here is ticked. */
  overrides: Record<string, boolean | undefined>;
  started: MediaSetupStarted | null;
  apps: Record<string, MediaApp | undefined>;
  appError: Record<string, string | undefined>;
  isTicked: (id: string) => boolean;
  setTicked: (id: string, on: boolean) => void;
  /** Starts the setup; resolves with the problem in words, or null once the jobs exist. The password is not kept. */
  setup: (request: MediaSetupRequest) => Promise<string | null>;
  dismissProgress: () => void;
  loadApp: (id: string) => Promise<void>;
  reset: () => void;
}

export const useMediaStore = create<MediaState>()((set, get) => ({
  overrides: {},
  started: null,
  apps: {},
  appError: {},

  isTicked: (id) => get().overrides[id] ?? true,
  setTicked: (id, on) => set((s) => ({ overrides: { ...s.overrides, [id]: on } })),

  setup: async (request) => {
    try {
      set({ started: await setupMedia(request), overrides: {} });
      return null;
    } catch (reason) {
      return requestErrorMessage(reason, 'Yard could not start the setup.');
    }
  },

  dismissProgress: () => set({ started: null }),

  loadApp: async (id) => {
    try {
      const app = await getMediaApp(id);
      set((s) => ({ apps: { ...s.apps, [id]: app }, appError: { ...s.appError, [id]: undefined } }));
    } catch (reason) {
      set((s) => ({ appError: { ...s.appError, [id]: requestErrorMessage(reason, 'Yard could not read this app’s connections.') } }));
    }
  },

  reset: () => set({ overrides: {}, started: null, apps: {}, appError: {} }),
}));
