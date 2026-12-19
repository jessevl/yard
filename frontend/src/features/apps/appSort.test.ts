/**
 * @file appSort.test.ts
 * @description The Apps list order: each column sorts both ways, ties fall back to the name, an app with no reading is last by CPU and memory, a header click flips or starts in the useful direction, and the choice survives a reload.
 */
import { beforeEach, describe, expect, it } from 'vitest';
import type { App } from '@/api';
import { DEFAULT_SORT, nextSort, sortApps, storedSort, storeSort } from './appSort';

const app = (name: string, patch: Partial<App> = {}) => ({ slug: name.toLowerCase(), name, state: 'running', usage: null, updateAvailable: false, ...patch }) as App;
const APPS = [
  app('Sonarr', { state: 'stopped', usage: { cpuPercent: 0, memBytes: 0 } }),
  app('Immich', { usage: { cpuPercent: 30, memBytes: 2e9 }, updateAvailable: true }),
  app('Drift', { usage: { cpuPercent: 3, memBytes: 4e8 } }),
  app('Jellyfin', { state: 'unhealthy' }),
];
const names = (apps: App[]) => apps.map((a) => a.name);

describe('sortApps', () => {
  it('sorts by name both ways', () => {
    expect(names(sortApps(APPS, { key: 'name', dir: 'asc' }))).toEqual(['Drift', 'Immich', 'Jellyfin', 'Sonarr']);
    expect(names(sortApps(APPS, { key: 'name', dir: 'desc' }))).toEqual(['Sonarr', 'Jellyfin', 'Immich', 'Drift']);
  });
  it('puts what needs a look first by state', () => {
    expect(names(sortApps(APPS, { key: 'state', dir: 'asc' }))).toEqual(['Jellyfin', 'Drift', 'Immich', 'Sonarr']);
  });
  it('sorts CPU and memory with unread apps last when most first', () => {
    expect(names(sortApps(APPS, { key: 'cpu', dir: 'desc' }))).toEqual(['Immich', 'Drift', 'Sonarr', 'Jellyfin']);
    expect(names(sortApps(APPS, { key: 'memory', dir: 'desc' }))).toEqual(['Immich', 'Drift', 'Sonarr', 'Jellyfin']);
  });
  it('lists apps with an update first, then by name', () => {
    expect(names(sortApps(APPS, { key: 'updates', dir: 'desc' }))).toEqual(['Immich', 'Drift', 'Jellyfin', 'Sonarr']);
  });
  it('does not change the list it was given', () => {
    const before = names(APPS);
    sortApps(APPS, { key: 'cpu', dir: 'desc' });
    expect(names(APPS)).toEqual(before);
  });
});

describe('nextSort and the stored choice', () => {
  beforeEach(() => window.localStorage.clear());
  it('flips the same column and starts a new one the useful way round', () => {
    expect(nextSort({ key: 'name', dir: 'asc' }, 'name')).toEqual({ key: 'name', dir: 'desc' });
    expect(nextSort({ key: 'name', dir: 'asc' }, 'cpu')).toEqual({ key: 'cpu', dir: 'desc' });
    expect(nextSort({ key: 'cpu', dir: 'desc' }, 'state')).toEqual({ key: 'state', dir: 'asc' });
  });
  it('remembers the order on this device and ignores a damaged value', () => {
    expect(storedSort()).toEqual(DEFAULT_SORT);
    storeSort({ key: 'memory', dir: 'desc' });
    expect(storedSort()).toEqual({ key: 'memory', dir: 'desc' });
    window.localStorage.setItem('yard.apps.sort', '{"key":"nope","dir":"up"}');
    expect(storedSort()).toEqual(DEFAULT_SORT);
  });
});
