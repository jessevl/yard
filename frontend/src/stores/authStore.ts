/**
 * @file authStore.ts
 * @description Where the session stands, which decides the whole screen: `setup` while no admin exists, `signed-out` without a valid token, `ready` once `/api/yard/me` answered, and `starting` and `error` around them. Setup, sign-in and sign-out go through here; a token that disappears (a 401 anywhere clears it, see api/client.ts, or another tab signed out) sends the app back to sign-in.
 * Based on drift@62684fe:frontend/src/stores/authStore.ts and app/useAppSession.ts (one store here: Yard has no workspaces to open).
 * Used by: the root layout, the setup and sign-in screens, the rail's account menu.
 */
import { resetSuiteApps } from '@frameer/shell/suiteApps';
import { create } from 'zustand';
import { finishSetup, getMe, getSetupStatus, isAuthenticated, login, logout, onAuthChange, requestErrorMessage, statusOf, type Credentials, type Me, type SetupFinish } from '@/api';

export type Phase = 'starting' | 'setup' | 'signed-out' | 'ready' | 'error';

interface AuthState {
  phase: Phase;
  me: Me | null;
  /** True on the public sign-in name: sign-in needs two-step and, once in, only apps can be opened from here. */
  gate: boolean;
  /** Why the app could not start (phase `error`). */
  errorMessage: string | null;
  /** Finds out where the session stands: setup, signed out or ready. */
  start: () => Promise<void>;
  /** Creates the first admin (signed in on success). Throws the request error for the form to show. */
  completeSetup: (input: SetupFinish) => Promise<void>;
  /** Signs in. Throws the request error for the form to show. */
  signIn: (credentials: Credentials) => Promise<void>;
  signOut: () => Promise<void>;
}

const UNREACHABLE = 'Yard did not answer. Check that the server is running, then try again.';

export const useAuthStore = create<AuthState>()((set, get) => {
  /** With a token in hand: who is it? A 401 has already cleared the token (api/client.ts), so that is a sign-out. */
  const loadMe = async () => {
    try {
      const me = await getMe();
      set({ phase: 'ready', me, errorMessage: null });
    } catch (error) {
      if (statusOf(error) === 401 || statusOf(error) === 403) {
        set({ phase: 'signed-out', me: null, errorMessage: null });
        return;
      }
      set({ phase: 'error', me: null, errorMessage: requestErrorMessage(error, UNREACHABLE) });
    }
  };

  return {
    phase: 'starting',
    me: null,
    gate: false,
    errorMessage: null,

    start: async () => {
      set({ phase: 'starting', errorMessage: null });
      try {
        const { needed, gate = false } = await getSetupStatus();
        set({ gate });
        if (needed) {
          set({ phase: 'setup', me: null });
          return;
        }
      } catch (error) {
        set({ phase: 'error', errorMessage: requestErrorMessage(error, UNREACHABLE) });
        return;
      }
      if (!isAuthenticated()) {
        set({ phase: 'signed-out', me: null });
        return;
      }
      await loadMe();
    },

    completeSetup: async (input) => {
      await finishSetup(input);
      await loadMe();
    },

    signIn: async (credentials) => {
      await login(credentials);
      await loadMe();
    },

    signOut: async () => {
      try {
        await logout();
      } finally {
        resetSuiteApps();
        // Signed out here whatever the server said: the token is gone (logout clears it in all cases).
        if (get().phase !== 'setup') set({ phase: 'signed-out', me: null });
      }
    },
  };
});

/** Follows the token: when it goes away while the app is open (a 401, sign-out in another tab), show sign-in. Returns the unsubscribe function. */
export function followAuthToken(): () => void {
  return onAuthChange((valid) => {
    if (!valid && useAuthStore.getState().phase === 'ready') useAuthStore.setState({ phase: 'signed-out', me: null });
  });
}
