/**
 * @file suiteStore.ts
 * @description The suite section's state (Harbour, Drift, Lighthouse and Reel): the bundled apps with their install and claim state, the answers an install needs (household name, who the admin is, e-mail; the time zone comes from the server), the one-time links while Yard holds them, and each app's address. Links are secrets held in memory here too: never persisted, dropped on reload.
 * Used by: the first-run apps step and the New app page's suite section.
 */
import { create } from 'zustand';
import { getClaimLink, getIdentity, isSuiteId, installSuiteApp, listAppRoutes, listSuite, refreshSuiteClaim, requestErrorMessage, type ClaimLink, type FilesChoice, type SuiteApp, type SuiteId } from '@/api';

export interface SuiteForm {
  householdName: string;
  adminName: string;
  email: string;
}

interface SuiteState {
  apps: SuiteApp[];
  loaded: boolean;
  error: string | null;
  form: SuiteForm;
  timeZone: string;
  /** Yard's own address for an app, from its route; absent until one exists. */
  hosts: Partial<Record<SuiteId, string>>;
  links: Partial<Record<SuiteId, ClaimLink>>;
  installing: SuiteId | null;
  installErrors: Partial<Record<SuiteId, string>>;
  /** Where the next install puts the app's files; empty takes Yard's pick. */
  files: FilesChoice;
  refreshing: SuiteId | null;
  refreshErrors: Partial<Record<SuiteId, string>>;
  load: () => Promise<void>;
  setForm: (patch: Partial<SuiteForm>) => void;
  setFiles: (files: FilesChoice) => void;
  install: (id: SuiteId) => Promise<boolean>;
  /** Asks the app for a fresh setup link; the claim then shows as pending until it arrives. */
  refresh: (id: SuiteId) => Promise<void>;
  reset: () => void;
}

const EMPTY_FORM: SuiteForm = { householdName: '', adminName: '', email: '' };

const initial = (): Pick<SuiteState, 'apps' | 'loaded' | 'error' | 'form' | 'timeZone' | 'hosts' | 'links' | 'installing' | 'installErrors' | 'files' | 'refreshing' | 'refreshErrors'> => ({ apps: [], loaded: false, error: null, form: { ...EMPTY_FORM }, timeZone: '', hosts: {}, links: {}, installing: null, installErrors: {}, files: {}, refreshing: null, refreshErrors: {} });

/** The address a person opens an app at: its route when Yard has one, else the name Yard gives it at install. */
export function suiteAddress(id: SuiteId, hosts: Partial<Record<SuiteId, string>>): string {
  return `https://${hosts[id] ?? `${id}.local`}`;
}

/** True while something is still moving (a deploy or a claim), so the screen keeps asking. */
export function suiteBusy(apps: readonly SuiteApp[]): boolean {
  return apps.some((a) => a.state === 'deploying' || a.claim === 'pending');
}

export const useSuiteStore = create<SuiteState>()((set, get) => ({
  ...initial(),

  load: async () => {
    try {
      const apps = await listSuite();
      set({ apps, loaded: true, error: null });
      const links = { ...get().links };
      await Promise.all(
        apps.map(async (app) => {
          if (app.claim !== 'ready') {
            delete links[app.id];
            return;
          }
          const link = await getClaimLink(app.id).catch(() => null);
          if (link) links[app.id] = link;
          else delete links[app.id];
        }),
      );
      set({ links });
    } catch (reason) {
      set({ loaded: true, error: requestErrorMessage(reason, 'Yard could not read the suite.') });
    }
    // Best effort: names and addresses only prefill and link.
    if (get().timeZone === '') {
      const identity = await getIdentity().catch(() => null);
      if (identity) {
        set((s) => ({ timeZone: identity.timezone, form: s.form.householdName === '' ? { ...s.form, householdName: identity.prettyName || identity.hostname } : s.form }));
      }
    }
    const routes = await listAppRoutes().catch(() => null);
    if (routes) {
      const hosts: Partial<Record<SuiteId, string>> = {};
      for (const route of routes.routes) {
        if (isSuiteId(route.app)) hosts[route.app] ??= route.domainHost || route.host;
      }
      set({ hosts });
    }
  },

  setForm: (patch) => set((s) => ({ form: { ...s.form, ...patch } })),

  setFiles: (files) => set({ files }),

  install: async (id) => {
    const { form, timeZone, files } = get();
    set((s) => ({ installing: id, installErrors: { ...s.installErrors, [id]: '' } }));
    try {
      await installSuiteApp(id, {
        household: { name: form.householdName.trim(), timeZone: timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC' },
        admin: { name: form.adminName.trim(), email: form.email.trim() },
      }, files);
      set({ installing: null });
      await get().load();
      return true;
    } catch (reason) {
      set((s) => ({ installing: null, installErrors: { ...s.installErrors, [id]: requestErrorMessage(reason, 'Yard could not install that.') } }));
      return false;
    }
  },

  refresh: async (id) => {
    set((s) => ({ refreshing: id, refreshErrors: { ...s.refreshErrors, [id]: '' } }));
    try {
      await refreshSuiteClaim(id);
    } catch (reason) {
      set((s) => ({ refreshErrors: { ...s.refreshErrors, [id]: requestErrorMessage(reason, 'Yard could not ask for a new link.') } }));
    }
    set({ refreshing: null });
    await get().load();
  },

  reset: () => set(initial()),
}));
