/**
 * @file homeDomainStore.ts
 * @description The home domain: its status (polled by the card while a step is pending), the provider registry, and save and remove. The status is the server's report, so a save puts the answer in at once and the checklist turns green as the polls come in.
 * Used by: the home domain card.
 */
import { create } from 'zustand';
import { checkHomeDomain, getHomeDomain, listHomeProviders, removeHomeDomain, requestErrorMessage, saveHomeDomain, type HomeDomainStatus, type HomeInput, type HomeProvider } from '@/api';

interface HomeDomainState {
  status: HomeDomainStatus | null;
  providers: HomeProvider[] | null;
  error: string | null;
  /** The server's word that the domain was saved but something else did not happen (the proxy, the record). */
  warning: string | null;
  loadProviders: () => Promise<void>;
  /** Reads the status again; a failed read keeps what was shown. */
  refresh: () => Promise<void>;
  /** Asks the server to check everything now (or just reads again when this Yard cannot). */
  check: () => Promise<void>;
  /** Saves; throws the request error for the form to show. */
  save: (input: HomeInput) => Promise<void>;
  /** Resolves to null on success, or the sentence to show in the confirmation. */
  remove: () => Promise<string | null>;
}

export const useHomeDomainStore = create<HomeDomainState>()((set, get) => ({
  status: null,
  providers: null,
  error: null,
  warning: null,

  loadProviders: async () => {
    if (get().providers) return;
    try {
      set({ providers: await listHomeProviders() });
    } catch (error) {
      set({
        error: requestErrorMessage(error, 'Yard could not read the list of DNS providers.'),
      });
    }
  },

  refresh: async () => {
    try {
      set({ status: await getHomeDomain(), error: null });
    } catch (error) {
      set({
        error: requestErrorMessage(error, 'Yard could not read the home domain.'),
      });
    }
  },

  check: async () => {
    try {
      const fresh = await checkHomeDomain();
      if (fresh) set({ status: fresh, error: null });
      else await get().refresh();
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not check the home domain.') });
    }
  },

  save: async (input) => {
    const answer = await saveHomeDomain(input);
    set({
      status: answer.homeDomain,
      warning: answer.warning ?? null,
      error: null,
    });
  },

  remove: async () => {
    try {
      const answer = await removeHomeDomain();
      set({ warning: answer.warning ?? null, error: null });
      await get().refresh();
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not remove the home domain.');
    }
  },
}));
