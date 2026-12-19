/**
 * @file sessionsStore.ts
 * @description The signed-in admin's own sessions: list, sign one out, sign out all the others.
 * Used by: the Sessions screen.
 */
import { create } from 'zustand';
import { listSessions, requestErrorMessage, revokeOtherSessions, revokeSession, type Session } from '@/api';

interface SessionsState {
  sessions: Session[];
  loaded: boolean;
  error: string | null;
  load: () => Promise<void>;
  revoke: (id: string) => Promise<void>;
  revokeOthers: () => Promise<void>;
}

export const useSessionsStore = create<SessionsState>()((set, get) => ({
  sessions: [],
  loaded: false,
  error: null,

  load: async () => {
    try {
      set({ sessions: await listSessions(), loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read your sessions.') });
    }
  },
  revoke: async (id) => {
    try {
      await revokeSession(id);
      await get().load();
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not sign that session out.') });
    }
  },
  revokeOthers: async () => {
    try {
      await revokeOtherSessions();
      await get().load();
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not sign the other sessions out.') });
    }
  },
}));
