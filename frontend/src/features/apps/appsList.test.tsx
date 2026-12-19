/**
 * @file appsList.test.tsx
 * @description The Apps list in its new look: the summary tiles (running of all, memory, storage by kind from the map, updates), the Storage column from the storage map (app data and files, a dash when unmeasured), the "Update" pill above the version, a suite app's own icon, a stopped app dimmed, and the sums in appSpace.
 */
import { render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, MapDisk, MapPart, StorageMap } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useHostStore } from '@/stores/hostStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { AppsPage } from './AppsPage';
import { appSpaceOf, appsStorage } from './appSpace';

const api = vi.hoisted(() => ({
  listApps: vi.fn(),
  listUpdates: vi.fn(),
  listAppRoutes: vi.fn(),
  getStorageMap: vi.fn(),
  getHostSummary: vi.fn(),
  getHostCurrent: vi.fn(),
  getHostHistory: vi.fn(),
  getStorageSummary: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(slug: string, patch: Partial<App> = {}): App {
  return { slug, name: slug[0]?.toUpperCase() + slug.slice(1), managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 1, usage: { cpuPercent: 2, memBytes: 800e6 }, version: '1.0', image: `${slug}:1`, hostNetwork: false, gpu: false, icon: { initials: slug.slice(0, 2), hue: 'blue' }, source: 'compose', ...patch };
}

const part = (patch: Partial<MapPart>): MapPart => ({ kind: 'app', ref: '', label: '', apps: [], path: '/p', bytes: 0, backup: { state: 'covered', jobs: [], last: null }, ...patch });
const disk = (parts: MapPart[]): MapDisk => ({ serial: 'S1', name: 'system', role: 'system', use: ['apps', 'files'], bytes: 1000e9, free: 500e9, attached: true, mounted: true, parts, ifLost: '' });
const map = (parts: MapPart[]): StorageMap => ({ disks: [disk(parts)], summary: { sentence: '', worst: 'covered' } });

const MAP = map([
  part({ ref: 'immich', label: 'Immich', role: 'data', bytes: 1.4e9 }),
  part({ ref: 'immich', label: 'Immich files', role: 'files', bytes: 420e9 }),
  part({ ref: 'drift', label: 'Drift', role: 'data', bytes: 410e6 }),
  part({ kind: 'folder', ref: 'photos', label: 'Photos', apps: ['Immich', 'Drift'], bytes: 10e9 }),
  part({ ref: 'sonarr', label: 'Sonarr', role: 'data', bytes: null }),
]);

describe('appSpace', () => {
  it('splits an app into data and files from its parts, and a folder it names counts as files', () => {
    expect(appSpaceOf(MAP, app('immich'))).toEqual({ appData: 1.4e9, files: 430e9 });
    expect(appSpaceOf(MAP, app('drift'))).toEqual({ appData: 410e6, files: 10e9 });
  });

  it('has no sizes for an unmeasured app or an unknown map', () => {
    expect(appSpaceOf(MAP, app('sonarr'))).toEqual({ appData: null, files: null });
    expect(appSpaceOf(null, app('immich'))).toEqual({ appData: null, files: null });
  });

  it('counts a folder two apps share once in the total, by kind', () => {
    const total = appsStorage(MAP, [app('immich'), app('drift')]);
    expect(total.segments.map((s) => [s.kind, Math.round(s.bytes)])).toEqual([
      ['appData', 1.81e9],
      ['files', 430e9],
    ]);
    expect(total.total).toBe(1000e9);
  });
});

describe('appSpace with an app that owns a piece of a shared folder', () => {
  const inFolder = { id: 'media', name: 'Media stack' };
  const M = map([
    part({ kind: 'folder', ref: 'media', label: 'Media stack', apps: ['Reel', 'Sab'], bytes: 600e9 }),
    part({ ref: 'reel', label: 'Reel', role: 'files', bytes: 500e9, inFolder }),
    part({ ref: 'sab', label: 'Sab', role: 'files', bytes: 80e9, inFolder }),
  ]);

  it('gives each app its own piece, not the whole folder again', () => {
    expect(appSpaceOf(M, app('reel')).files).toBe(500e9);
    expect(appSpaceOf(M, app('sab')).files).toBe(80e9);
  });

  it('counts the pieces in the Storage tile once, and the folder instead when another app names it whole', () => {
    expect(appsStorage(M, [app('reel'), app('sab')]).used).toBe(580e9);
    const whole = map([part({ kind: 'folder', ref: 'media', label: 'Media stack', apps: ['Reel', 'Sab', 'Other'], bytes: 600e9 }), ...M.disks.flatMap((d) => d.parts.slice(1))]);
    expect(appsStorage(whole, [app('other'), app('reel')]).used).toBe(600e9);
  });
});

describe('AppsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    const apps = [
      app('immich', { updateAvailable: true }),
      app('drift', { state: 'restarting' }),
      app('sonarr', { usage: null, state: 'stopped' }),
    ];
    const list = { apps, system: [], counts: { all: 3, running: 1, attention: 1, stopped: 1, updates: 1, unmanaged: 0 }, totals: { containers: 3, cpuPercent: 4, memBytes: 1.6e9 } };
    useAppsStore.setState({ list, detail: {} });
    useStorageMapStore.setState({ map: MAP, error: null });
    useHostStore.setState({ summary: { memTotal: 16e9 } as never });
    useUpdatesStore.setState({ states: { immich: { slug: 'immich', policy: 'ask', checkedAt: '2026-11-02T12:00:00Z', available: true, images: [] } }, runs: {}, checking: {}, checkError: {}, routes: {}, allError: null });
    api.listApps.mockResolvedValue(list);
    api.listUpdates.mockResolvedValue({ apps: [], available: 0 });
    api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [] });
    api.getStorageMap.mockResolvedValue(MAP);
    api.getHostSummary.mockResolvedValue({ memTotal: 16e9 });
    api.getHostCurrent.mockRejectedValue(new Error('x'));
    api.getHostHistory.mockRejectedValue(new Error('x'));
    api.getStorageSummary.mockRejectedValue(new Error('x'));
  });

  it('shows four tiles: running of all, memory of the total, storage by kind and updates ready', () => {
    render(<AppsPage />);
    const tiles = within(screen.getByTestId('apps-summary'));
    expect(tiles.getByRole('region', { name: 'Running' })).toHaveTextContent('1of 3');
    expect(tiles.getByRole('region', { name: 'Running' })).toHaveTextContent('1 restarting');
    expect(tiles.getByRole('region', { name: 'Running' })).toHaveTextContent('1 stopped');
    expect(tiles.getByRole('region', { name: 'Memory' })).toHaveTextContent('of 16 GB');
    expect(tiles.getByRole('meter', { name: /Apps use 10 percent/ })).toBeInTheDocument();
    expect(tiles.getByRole('region', { name: 'Storage' })).toHaveTextContent(/App data/);
    expect(tiles.getByRole('region', { name: 'Updates' })).toHaveTextContent('1ready');
    expect(tiles.getByRole('region', { name: 'Updates' })).toHaveTextContent(/Checked/);
  });

  it('draws a row with the state as a dot and a word, the storage sizes and the update pill beside the version (one line, so every row is as high)', () => {
    render(<AppsPage />);
    const row = within(screen.getByTestId('app-row-immich'));
    expect(row.getByText('Running')).toBeInTheDocument();
    expect(row.getByText('1.4 GB')).toBeInTheDocument();
    expect(row.getByText('430 GB')).toBeInTheDocument();
    const pill = row.getByTestId('update-badge');
    expect(row.getByText('1.0').compareDocumentPosition(pill)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(within(screen.getByTestId('app-row-drift')).getByText('Restarting')).toBeInTheDocument();
  });

  it('leaves the storage empty when nothing is measured and dims a stopped app', () => {
    render(<AppsPage />);
    const row = screen.getByTestId('app-row-sonarr');
    expect(within(row).getByText('Stopped')).toBeInTheDocument();
    expect(row.className).toContain('text-[var(--ink-2)]');
    expect(within(row).queryByText(/GB|MB/)).not.toBeInTheDocument();
  });

  it('shows the suite app with its own icon and the others with their initials', () => {
    render(<AppsPage />);
    expect(within(screen.getByTestId('app-row-drift')).getByTestId('suite-icon-drift')).toBeInTheDocument();
    expect(within(screen.getByTestId('app-row-immich')).queryByTestId('suite-icon-immich')).not.toBeInTheDocument();
    expect(within(screen.getByTestId('app-row-immich')).getByText('I')).toBeInTheDocument();
  });
});
