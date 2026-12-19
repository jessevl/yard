/**
 * @file registriesStore.ts
 * @description Private registry sign-ins and the result of testing each one. The password or token is sent once and never kept here.
 * Used by: the Registries card on the Docker images page.
 */
import { create } from 'zustand';
import { listRegistries, removeRegistry, requestErrorMessage, saveRegistry, testRegistry, type RegistryLogin, type RegistryTest } from '@/api';

interface RegistriesState {
  registries: RegistryLogin[] | null;
  /** The last test per host; `pending` while it runs. */
  tests: Record<string, RegistryTest | 'pending'>;
  error: string | null;
  load: () => Promise<void>;
  /** Resolves to the saved registry name, or null when saving failed (the error is in `error`). */
  save: (input: { host: string; username: string; secret: string }) => Promise<string | null>;
  test: (host: string) => Promise<void>;
  remove: (host: string) => Promise<void>;
}

export const useRegistriesStore = create<RegistriesState>()((set, get) => ({
  registries: null,
  tests: {},
  error: null,

  load: async () => {
    try {
      set({ registries: await listRegistries(), error: null });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the registry sign-ins.') });
    }
  },

  save: async (input) => {
    try {
      const { registry, warning } = await saveRegistry(input);
      await get().load();
      if (warning) set({ error: warning });
      return registry.host;
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not save the sign-in.') });
      return null;
    }
  },

  test: async (host) => {
    set((s) => ({ tests: { ...s.tests, [host]: 'pending' } }));
    try {
      const result = await testRegistry(host);
      set((s) => ({ tests: { ...s.tests, [host]: result } }));
    } catch (error) {
      set((s) => ({ tests: { ...s.tests, [host]: { ok: false, message: requestErrorMessage(error, 'Yard could not run the test.') } } }));
    }
  },

  remove: async (host) => {
    try {
      await removeRegistry(host);
      set((s) => ({ tests: Object.fromEntries(Object.entries(s.tests).filter(([key]) => key !== host)) }));
      await get().load();
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not remove the sign-in.') });
    }
  },
}));
