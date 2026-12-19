/**
 * @file appsStore.ts
 * @description Apps as Docker shows them: the list (with counts and totals) and each app opened in detail. Two live sources keep them current: `apps/<slug>` sends an app's fresh object when one of its containers changes, and `metrics/apps` sends every container's usage every 30 s, which is summed into each app here.
 * Used by: the Overview's Apps card, Apps, App detail, the Logs page and the Apps pane's counts.
 */
import { create } from 'zustand';
import { getApp, getContainerHistory, getProjectHistory, listApps, requestErrorMessage, type App, type AppList, type AppMessage, type ContainerSample, type Point } from '@/api';

interface AppsState {
  list: AppList | null;
  listError: string | null;
  detail: Record<string, App | undefined>;
  detailError: Record<string, string | undefined>;
  /** An app's CPU over the last 24 h (App detail's tile), by slug. */
  cpuDay: Record<string, Point[] | undefined>;
  loadList: () => Promise<void>;
  loadApp: (slug: string) => Promise<void>;
  applyApp: (message: AppMessage) => void;
  loadCpuDay: (app: App) => Promise<void>;
  applySamples: (samples: readonly ContainerSample[]) => void;
}

/** The app with each container's latest usage, and the app's usage as their sum (null when none has a sample). */
export function withSamples(app: App, byId: ReadonlyMap<string, ContainerSample>): App {
  let cpu = 0;
  let mem = 0;
  let any = false;
  const containers = app.containers.map((container) => {
    const sample = byId.get(container.id);
    const usage = sample ? { cpuPercent: sample.cpu, memBytes: sample.mem } : container.usage;
    if (usage) {
      cpu += usage.cpuPercent;
      mem += usage.memBytes;
      any = true;
    }
    return sample ? { ...container, usage } : container;
  });
  return { ...app, containers, usage: any ? { cpuPercent: cpu, memBytes: mem } : null };
}

/** Replaces an app in the list by slug, adds it when new, or drops it when removed. */
export function mergeApp(apps: readonly App[], message: AppMessage): App[] {
  if ('removed' in message) return apps.filter((app) => app.slug !== message.slug);
  const index = apps.findIndex((app) => app.slug === message.slug);
  if (index < 0) return [...apps, message];
  return apps.map((app, i) => (i === index ? message : app));
}

export const useAppsStore = create<AppsState>()((set, get) => ({
  list: null,
  listError: null,
  detail: {},
  detailError: {},
  cpuDay: {},

  loadList: async () => {
    try {
      set({ list: await listApps(), listError: null });
    } catch (error) {
      set({ listError: requestErrorMessage(error, 'Yard could not read the apps from Docker.') });
    }
  },

  loadApp: async (slug) => {
    try {
      const app = await getApp(slug);
      set((s) => ({ detail: { ...s.detail, [slug]: app }, detailError: { ...s.detailError, [slug]: undefined } }));
    } catch (error) {
      set((s) => ({ detailError: { ...s.detailError, [slug]: requestErrorMessage(error, 'Yard could not read this app from Docker.') } }));
    }
  },

  applyApp: (message) => {
    const { list, detail } = get();
    const nextDetail = { ...detail };
    if ('removed' in message) delete nextDetail[message.slug];
    else nextDetail[message.slug] = message;
    set({ detail: nextDetail, list: list ? { ...list, apps: mergeApp(list.apps, message) } : list });
  },

  loadCpuDay: async (app) => {
    // A compose app sums its containers, including ones an update replaced; a docker-run container has its own.
    const main = app.containers[0];
    const request = app.kind === 'compose' && app.project ? getProjectHistory(app.project, ['cpu'], '24h') : main ? getContainerHistory(main.id, ['cpu'], '24h') : null;
    if (!request) return;
    try {
      const history = await request;
      set((s) => ({ cpuDay: { ...s.cpuDay, [app.slug]: [...(history.series.cpu ?? [])] } }));
    } catch {
      // 404: Yard never sampled it (nothing ran since Yard started); the tile says so.
      set((s) => ({ cpuDay: { ...s.cpuDay, [app.slug]: [] } }));
    }
  },

  applySamples: (samples) => {
    const byId = new Map(samples.map((sample) => [sample.id, sample]));
    set((s) => {
      const apps = s.list ? s.list.apps.map((app) => withSamples(app, byId)) : null;
      const managed = apps?.filter((app) => app.managed) ?? [];
      const totals = s.list
        ? {
            ...s.list.totals,
            cpuPercent: managed.reduce((sum, app) => sum + (app.usage?.cpuPercent ?? 0), 0),
            memBytes: managed.reduce((sum, app) => sum + (app.usage?.memBytes ?? 0), 0),
          }
        : null;
      const detail: Record<string, App | undefined> = {};
      for (const [slug, app] of Object.entries(s.detail)) detail[slug] = app ? withSamples(app, byId) : app;
      return { detail, list: s.list && apps && totals ? { ...s.list, apps, totals } : s.list };
    });
  },
}));
