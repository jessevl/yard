/**
 * @file appPanelStore.ts
 * @description What App detail's side panel reads besides the app itself: how big its data is (measured folders from Storage's usage view, volume sizes from Docker's volumes), which backup jobs cover it with their last result, and the switches for the ways in (Tailnet and Public) on its routes. Each part is read on its own and a failure leaves that part out instead of the panel. `setWay` sends the whole route back with one way changed, because the routes API replaces a route.
 * Used by: App detail's side panel.
 */
import { create } from 'zustand';
import { getBackups, getDockerPage, getUsage, listRoutes, requestErrorMessage, updateRoute, type AppUsage, type BackupJob, type Route } from '@/api';
import { useUpdatesStore } from './updatesStore';

interface AppPanelState {
  usage: Record<string, AppUsage | undefined>;
  /** Volume sizes in bytes by volume name. */
  volumes: Record<string, number | undefined>;
  jobs: BackupJob[] | null;
  loadData: () => Promise<void>;
  loadBackups: () => Promise<void>;
  /** Turns the Tailnet or Public way, or plain HTTP at home, of a route on or off; resolves with the problem in words, or null. */
  setWay: (routeId: string, way: 'tailnet' | 'public' | 'homeHttp', on: boolean) => Promise<string | null>;
}

export const useAppPanelStore = create<AppPanelState>()((set) => ({
  usage: {},
  volumes: {},
  jobs: null,

  loadData: async () => {
    const [usage, volumes] = await Promise.allSettled([getUsage(), getDockerPage('volumes')]);
    set((s) => ({
      usage: usage.status === 'fulfilled' ? Object.fromEntries(usage.value.apps.map((a) => [a.slug, a])) : s.usage,
      volumes: volumes.status === 'fulfilled' ? Object.fromEntries(volumes.value.volumes.map((v) => [v.name, v.size])) : s.volumes,
    }));
  },

  loadBackups: async () => {
    try {
      set({ jobs: (await getBackups()).jobs });
    } catch {
      set((s) => ({ jobs: s.jobs ?? [] }));
    }
  },

  setWay: async (routeId, way, on) => {
    try {
      const route: Route | undefined = (await listRoutes()).routes.find((r) => r.id === routeId);
      if (!route) return 'This route is gone. Reload the page.';
      await updateRoute(routeId, { host: route.host, app: route.app, target: route.target, home: route.home, tailnet: route.tailnet, public: route.public, forwardAuth: route.forwardAuth, rateLimit: route.rateLimit, checklist: route.checklist, homeHttp: route.homeHttp, keyedDoors: route.keyedDoors, [way]: on });
      await useUpdatesStore.getState().loadRoutes();
      return null;
    } catch (error) {
      return requestErrorMessage(error, 'Yard could not change this route.');
    }
  },
}));
