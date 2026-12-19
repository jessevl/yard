/**
 * @file networkStore.ts
 * @description Routes and the proxy: the list with Yard's own name, the proxy's status (with the certificate authority for own domains), the router steps and certificates for public routes, and saving, deleting and applying. A save that the server accepted but could not push to the proxy keeps a warning for the screen to show.
 * Used by: the Network screen.
 */
import { create } from 'zustand';
import {
  applyNetwork,
  createRoute,
  deleteRoute,
  checkPublic,
  getCertificates,
  getNetworkStatus,
  getPublicIp,
  getPublicSteps,
  listRoutes,
  requestErrorMessage,
  saveAcme,
  saveGate,
  saveIPv6Home,
  saveLocalNames,
  savePublicIp,
  updateRoute,
  type GateSettings,
  type NetworkStatus,
  type PublicCheckResult,
  type PublicIp,
  type PublicSteps,
  type RouteCertificate,
  type Route,
  type RouteInput,
} from '@/api';

interface NetworkState {
  yardHost: string;
  routes: Route[];
  status: NetworkStatus | null;
  /** "Sign in from the internet"; null until read. */
  gate: GateSettings | null;
  steps: PublicSteps | null;
  /** The certificate of each public route; null until read (or when reading failed). */
  certificates: RouteCertificate[] | null;
  /** The home's public address; null until read. */
  publicIp: PublicIp | null;
  /** The last check of each public name made in this session. */
  checks: Record<string, PublicCheckResult>;
  loaded: boolean;
  error: string | null;
  /** The server's word that the proxy was not updated yet; shown until the next load. */
  warning: string | null;
  load: () => Promise<void>;
  /** Reads the router steps once; `force` reads them again (the ports change with the public names). */
  loadSteps: (force?: boolean) => Promise<void>;
  loadCertificates: () => Promise<void>;
  /** Reads the public address; `refresh` makes the box learn it now. */
  loadPublicIp: (refresh?: boolean) => Promise<void>;
  /** Changes the lookup address or the fixed address. Throws the request error for the dialog to show. */
  savePublicIp: (input: { lookupUrl?: string; manual?: string }) => Promise<void>;
  /** Checks one public name from the box; throws the request error. The routes are read again so the stations show the result. */
  check: (host: string) => Promise<PublicCheckResult>;
  /** Saves a new route (no id) or replaces one. Throws the request error for the editor to show. */
  save: (id: string | null, input: RouteInput) => Promise<void>;
  /** Resolves to null on success, or the sentence to show in the confirmation. */
  remove: (id: string) => Promise<string | null>;
  apply: () => Promise<void>;
  saveAcme: (input: { directory: string; email: string }) => Promise<void>;
  /** Turns the gate on or off. Throws the request error for the card to show; a warning (proxy not updated) is kept for the screen. */
  saveGate: (input: { enabled: boolean; host: string }) => Promise<void>;
  /** Turns .local names on or off. Throws the request error for the card to show; a warning is kept for the screen. */
  saveLocalNames: (on: boolean) => Promise<void>;
  saveIPv6Home: (on: boolean) => Promise<void>;
}

/** True while Yard announces no .local names: screens then show only a route's home domain name. */
export const useLocalNamesOff = () => useNetworkStore((s) => s.status?.localNames === false);

const byHost = (a: Route, b: Route) => a.host.localeCompare(b.host);

export const useNetworkStore = create<NetworkState>()((set, get) => ({
  yardHost: '',
  routes: [],
  status: null,
  gate: null,
  steps: null,
  certificates: null,
  publicIp: null,
  checks: {},
  loaded: false,
  error: null,
  warning: null,

  load: async () => {
    try {
      // The status is the proxy's own report; a failure there must not hide the routes.
      const [list, status] = await Promise.all([listRoutes(), getNetworkStatus().catch(() => null)]);
      set({ yardHost: list.yardHost, routes: [...list.routes].sort(byHost), status, gate: list.gate ?? null, loaded: true, error: null });
    } catch (error) {
      set({ loaded: true, error: requestErrorMessage(error, 'Yard could not read its routes.') });
    }
  },

  loadSteps: async (force = false) => {
    if (get().steps && !force) return;
    try {
      set({ steps: await getPublicSteps() });
    } catch (error) {
      set({ error: requestErrorMessage(error, 'Yard could not read the router steps.') });
    }
  },

  // A failed read keeps what was known: the gate then has no light rather than a wrong one.
  loadCertificates: async () => {
    try {
      set({ certificates: await getCertificates() });
    } catch {
      /* the pictures simply have no certificate light */
    }
  },

  loadPublicIp: async (refresh = false) => {
    try {
      set({ publicIp: await getPublicIp(refresh) });
    } catch {
      /* the row then simply has no address */
    }
  },

  savePublicIp: async (input) => {
    set({ publicIp: await savePublicIp(input) });
  },

  check: async (host) => {
    const result = await checkPublic(host);
    set({ checks: { ...get().checks, [host]: result } });
    void get().load();
    return result;
  },

  save: async (id, input) => {
    const saved = id ? await updateRoute(id, input) : await createRoute(input);
    const others = get().routes.filter((route) => route.id !== saved.route.id);
    set({ routes: [...others, saved.route].sort(byHost), warning: saved.warning ?? null, error: null });
    void get().load();
  },

  remove: async (id) => {
    try {
      const answer = await deleteRoute(id);
      set({ routes: get().routes.filter((route) => route.id !== id), warning: answer.warning ?? null, error: null });
      void get().load();
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not delete the route.');
    }
  },

  apply: async () => {
    let failure: string | null = null;
    try {
      await applyNetwork();
    } catch (error) {
      failure = requestErrorMessage(error, 'Yard could not update the proxy.');
    }
    await get().load();
    set({ warning: failure ? get().warning : null, error: failure });
  },

  saveAcme: async (input) => {
    const acme = await saveAcme(input);
    const status = get().status;
    if (status) set({ status: { ...status, acme } });
  },

  saveGate: async (input) => {
    const answer = await saveGate(input);
    set({ gate: answer.gate, warning: answer.warning ?? null });
    void get().load();
  },

  saveLocalNames: async (on) => {
    const answer = await saveLocalNames(on);
    set({ status: answer.status, warning: answer.warning ?? null });
    void get().load();
  },

  saveIPv6Home: async (on) => {
    const answer = await saveIPv6Home(on);
    set({ status: answer.status });
    void get().load();
  },
}));
