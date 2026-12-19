/**
 * @file appFilters.test.ts
 * @description The Apps filter tabs roll up Yard's apps by state, leave unmanaged ones out of the table, and follow a live state change.
 */
import { describe, expect, it } from 'vitest';
import type { App, AppState } from '@/api';
import { filterApps, rollup, searchApps, unmanagedApps } from './appFilters';

function app(slug: string, state: AppState, managed = true): App {
  return {
    slug,
    name: slug,
    managed,
    kind: 'compose',
    adoptable: !managed,
    state,
    containers: [],
    healthy: 0,
    usage: null,
    version: '1.0',
    image: `${slug}:1.0`,
    hostNetwork: false,
    gpu: false,
    icon: { initials: slug.slice(0, 2), hue: 'blue' },
  };
}

const apps = [app('immich', 'running'), app('jellyfin', 'running'), app('paperless', 'restarting'), app('broken', 'failed'), app('sick', 'unhealthy'), app('speedtest', 'stopped'), app('portainer', 'running', false), app('watchtower', 'failed', false)];

describe('app filters', () => {
  it('rolls up the tabs over Yard’s apps only', () => {
    expect(rollup(apps)).toEqual({ all: 6, running: 2, attention: 3, stopped: 1, updates: 0 });
  });

  it('filters the table and keeps unmanaged apps for the banner', () => {
    expect(filterApps(apps, 'attention').map((a) => a.slug)).toEqual(['paperless', 'broken', 'sick']);
    expect(filterApps(apps, 'running').map((a) => a.slug)).toEqual(['immich', 'jellyfin']);
    expect(filterApps(apps, 'updates')).toEqual([]);
    expect(unmanagedApps(apps).map((a) => a.slug)).toEqual(['portainer', 'watchtower']);
  });

  it('moves an app between tabs when its state changes', () => {
    const recovered = apps.map((a) => (a.slug === 'paperless' ? { ...a, state: 'running' as const } : a));
    expect(rollup(recovered)).toMatchObject({ running: 3, attention: 2 });
  });

  it('lists apps with an update, and keeps deploying and removing apps out of attention', () => {
    const mixed = [{ ...app('immich', 'running'), updateAvailable: true }, app('new', 'deploying'), app('old', 'removing'), { ...app('busy', 'updating'), updateAvailable: true }];
    expect(filterApps(mixed, 'updates').map((a) => a.slug)).toEqual(['immich', 'busy']);
    expect(rollup(mixed)).toEqual({ all: 4, running: 1, attention: 0, stopped: 0, updates: 2 });
  });
});

describe('app search', () => {
  it('matches every word against the name, slug, image and project', () => {
    expect(searchApps(apps, '').length).toBe(apps.length);
    expect(searchApps(apps, 'JELLY').map((a) => a.slug)).toEqual(['jellyfin']);
    expect(searchApps(apps, 'immich 1.0').map((a) => a.slug)).toEqual(['immich']);
    expect(searchApps(apps, 'nothing here')).toEqual([]);
  });
});
