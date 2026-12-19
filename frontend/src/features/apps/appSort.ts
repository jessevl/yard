/**
 * @file appSort.ts
 * @description How the Apps list is ordered: by name, state (what needs a look first), CPU, memory or "has an update", ascending or descending, remembered on this device. Pure comparators plus the small localStorage read and write, so the choice is tested.
 * Used by: AppsPage, AppsViews.
 */
import type { App, AppState } from '@/api';

export type SortKey = 'name' | 'state' | 'cpu' | 'memory' | 'updates';
export type SortDir = 'asc' | 'desc';
export interface Sort {
  key: SortKey;
  dir: SortDir;
}

export const SORT_KEYS: readonly { key: SortKey; label: string }[] = [
  { key: 'name', label: 'Name' },
  { key: 'state', label: 'Status' },
  { key: 'cpu', label: 'CPU' },
  { key: 'memory', label: 'Memory' },
  { key: 'updates', label: 'Updates' },
];

/** The phone's and the tiles' sort menu: the same orders the column headers give. */
export const SORT_CHOICES: readonly (Sort & { label: string })[] = [
  { key: 'name', dir: 'asc', label: 'Sort: name A to Z' },
  { key: 'name', dir: 'desc', label: 'Sort: name Z to A' },
  { key: 'state', dir: 'asc', label: 'Sort: needs a look first' },
  { key: 'cpu', dir: 'desc', label: 'Sort: most CPU' },
  { key: 'memory', dir: 'desc', label: 'Sort: most memory' },
  { key: 'updates', dir: 'desc', label: 'Sort: updates first' },
];

const SORT_STORE = 'yard.apps.sort';
export const DEFAULT_SORT: Sort = { key: 'name', dir: 'asc' };

/** Trouble first, then work in progress, then running, then stopped. */
const STATE_RANK: Record<AppState, number> = { failed: 0, unhealthy: 1, restarting: 2, waiting: 3, deploying: 4, updating: 5, removing: 6, running: 7, stopped: 8 };

const byName = (a: App, b: App) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' });

/** The value a numeric column sorts on; an app with no reading counts as the least. */
const usage = (app: App, key: 'cpu' | 'memory') => (app.usage ? (key === 'cpu' ? app.usage.cpuPercent : app.usage.memBytes) : -1);

function compare(a: App, b: App, key: SortKey): number {
  switch (key) {
    case 'name':
      return byName(a, b);
    case 'state':
      return STATE_RANK[a.state] - STATE_RANK[b.state];
    case 'cpu':
    case 'memory':
      return usage(a, key) - usage(b, key);
    case 'updates':
      return Number(Boolean(a.updateAvailable)) - Number(Boolean(b.updateAvailable));
  }
}

/** A copy of the apps in the chosen order; ties fall back to the name so the order never jumps. Numbers and updates are "most first" when descending, which is what a first click on them gives (see `nextSort`). */
export function sortApps(apps: readonly App[], sort: Sort): App[] {
  const sign = sort.dir === 'asc' ? 1 : -1;
  return [...apps].sort((a, b) => sign * compare(a, b, sort.key) || byName(a, b));
}

/** What a click on a column header does: the same column flips direction, a new one starts with the direction people want first (biggest and "has an update" first, the rest ascending). */
export function nextSort(current: Sort, key: SortKey): Sort {
  if (current.key === key) return { key, dir: current.dir === 'asc' ? 'desc' : 'asc' };
  return { key, dir: key === 'cpu' || key === 'memory' || key === 'updates' ? 'desc' : 'asc' };
}

export function storedSort(): Sort {
  try {
    const raw = JSON.parse(window.localStorage.getItem(SORT_STORE) ?? 'null') as Partial<Sort> | null;
    if (raw && SORT_KEYS.some((k) => k.key === raw.key) && (raw.dir === 'asc' || raw.dir === 'desc')) return { key: raw.key as SortKey, dir: raw.dir };
  } catch {
    // Unreadable or private mode: the default order.
  }
  return DEFAULT_SORT;
}

export function storeSort(sort: Sort): void {
  try {
    window.localStorage.setItem(SORT_STORE, JSON.stringify(sort));
  } catch {
    // Private mode: the choice lasts until the page closes.
  }
}
