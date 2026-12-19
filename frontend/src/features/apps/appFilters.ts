/**
 * @file appFilters.ts
 * @description The Apps page's filter tabs: All, Running, Needs attention, Stopped and Updates over Yard's own apps, and their counts. The counts are rolled up here from the apps as they are now, not taken from the list's `counts`, so a live state change moves an app between tabs at once. Unmanaged apps are not in the table; they are listed under the banner.
 * Used by: AppsPage.
 */
import type { App, AppState } from '@/api';

export type AppFilter = 'all' | 'running' | 'attention' | 'stopped' | 'updates';

export const FILTERS: readonly { id: AppFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'running', label: 'Running' },
  { id: 'attention', label: 'Needs attention' },
  { id: 'stopped', label: 'Stopped' },
  { id: 'updates', label: 'Updates' },
];

const ATTENTION: ReadonlySet<AppState> = new Set(['failed', 'unhealthy', 'restarting', 'waiting']);

/** Whether an app shows under a filter. The Updates tab lists the apps whose latest registry check found a newer image. */
export function matchesFilter(app: App, filter: AppFilter): boolean {
  switch (filter) {
    case 'all':
      return true;
    case 'running':
      return app.state === 'running';
    case 'attention':
      return ATTENTION.has(app.state);
    case 'stopped':
      return app.state === 'stopped';
    case 'updates':
      return Boolean(app.updateAvailable);
  }
}

/** Yard's apps under a filter, in the list's order. */
export function filterApps(apps: readonly App[], filter: AppFilter): App[] {
  return apps.filter((app) => app.managed && matchesFilter(app, filter));
}

/** The count of every tab. */
export function rollup(apps: readonly App[]): Record<AppFilter, number> {
  const managed = apps.filter((app) => app.managed);
  const counts = { all: 0, running: 0, attention: 0, stopped: 0, updates: 0 };
  for (const app of managed) for (const { id } of FILTERS) if (matchesFilter(app, id)) counts[id]++;
  return counts;
}

/** The apps Yard didn't start that the person has not chosen to ignore. */
export function unmanagedApps(apps: readonly App[]): App[] {
  return apps.filter((app) => !app.managed && !app.ignored);
}

/** The ones the person chose to ignore; they can be brought back. */
export function ignoredApps(apps: readonly App[]): App[] {
  return apps.filter((app) => !app.managed && app.ignored);
}

/** Apps whose name, slug, image or compose project contains every word typed. */
export function searchApps<T extends Pick<App, 'name' | 'slug' | 'image' | 'project'>>(apps: readonly T[], query: string): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [...apps];
  return apps.filter((app) => {
    const hay = `${app.name} ${app.slug} ${app.image} ${app.project ?? ''}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}
