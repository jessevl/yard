/**
 * @file appsScreens.test.tsx
 * @description The Apps list actions and the Updates page: the "…" menu of an app offers the actions that fit its state and starts the job, the table switches to tiles and searches, the Updates page lists apps with an update and opens Review update, whose Update now starts the job, and a container's menu runs its action through the container endpoint.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, Container, UpdateState } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { AppsPage } from './AppsPage';
import { appMenuItems } from './appMenuItems';
import { UpdatesPage } from './updates/UpdatesPage';
import { ContainerMenu } from './ContainerParts';

const api = vi.hoisted(() => ({
  listApps: vi.fn(),
  getApp: vi.fn(),
  runAppAction: vi.fn(),
  runContainerAction: vi.fn(),
  ignoreApp: vi.fn(),
  unignoreApp: vi.fn(),
  listUpdates: vi.fn(),
  startUpdate: vi.fn(),
  listAppRoutes: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function container(patch: Partial<Container> = {}): Container {
  return { id: 'c1', name: 'immich-server-1', service: 'server', image: 'img', condition: 'running', state: 'running', status: 'Up', health: 'healthy', exitCode: 0, oomKilled: false, restartCount: 0, created: '', ports: [], usage: null, ...patch };
}

function app(slug: string, patch: Partial<App> = {}): App {
  return { slug, name: slug[0]?.toUpperCase() + slug.slice(1), managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [container()], healthy: 1, usage: null, version: '1', image: `${slug}:1`, hostNetwork: false, gpu: false, icon: { initials: slug.slice(0, 2), hue: 'blue' }, source: 'compose', ...patch };
}

function update(slug: string): UpdateState {
  return { slug, policy: 'ask', checkedAt: '2026-10-28T12:00:00Z', available: true, images: [{ service: 'server', image: `${slug}:v1.2.3`, current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb', available: true, newer: {} }] };
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  useJobsStore.setState({ jobs: {}, actions: {} });
  useUpdatesStore.setState({ states: {}, runs: {}, checking: {}, checkError: {}, routes: {}, allError: null });
  const apps = [app('immich', { updateAvailable: true }), app('jellyfin', { state: 'stopped', containers: [container({ condition: 'stopped', state: 'exited' })] })];
  useAppsStore.setState({ list: { apps, system: [], counts: { all: 2, running: 1, attention: 0, stopped: 1, updates: 1, unmanaged: 0 }, totals: { containers: 2, cpuPercent: 0, memBytes: 0 } }, detail: {} });
  api.listApps.mockResolvedValue(useAppsStore.getState().list);
  api.runAppAction.mockResolvedValue({ jobId: 'j1' });
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'app.stop', resource: 'app:immich', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' });
  api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [] });
  api.listUpdates.mockResolvedValue({ apps: [update('immich')], available: 1 });
});

describe('app menu items', () => {
  const go = () => undefined;
  it('offers Restart and Stop for a running app and Start for a stopped one', () => {
    const running = appMenuItems(app('immich'), go, go, go).map((i) => i.label);
    expect(running).toEqual(['Open', 'Restart', 'Stop', 'Recreate', 'Shell', 'Logs', 'Remove…']);
    const stopped = appMenuItems(app('jellyfin', { state: 'stopped', containers: [container({ condition: 'stopped', state: 'exited' })] }), go, go, go);
    expect(stopped.map((i) => i.label)).toContain('Start');
    expect(stopped.find((i) => i.label === 'Shell')?.disabled).toBe(true);
  });

  it('leaves out Recreate and Remove for an app Yard did not start', () => {
    const labels = appMenuItems(app('portainer', { managed: false }), go, go, go).map((i) => i.label);
    expect(labels).not.toContain('Recreate');
    expect(labels).not.toContain('Remove…');
  });
});

describe('AppsPage', () => {
  it('runs a menu action as the app job', async () => {
    render(<AppsPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Immich actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Stop' }));
    await waitFor(() => expect(api.runAppAction).toHaveBeenCalledWith('immich', 'stop'));
  });

  it('switches to tiles, remembers it and searches', () => {
    render(<AppsPage />);
    expect(screen.getByTestId('apps-table')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Tiles' }));
    expect(screen.getByTestId('apps-tiles')).toBeInTheDocument();
    expect(window.localStorage.getItem('yard.apps.view')).toBe('tiles');
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search apps' }), { target: { value: 'jelly' } });
    expect(screen.queryByTestId('app-tile-immich')).not.toBeInTheDocument();
    expect(screen.getByTestId('app-tile-jellyfin')).toBeInTheDocument();
  });
});

describe('unmanaged apps', () => {
  it('ignores one, keeps it out of the banner and brings it back', async () => {
    api.ignoreApp.mockResolvedValue(undefined);
    api.unignoreApp.mockResolvedValue(undefined);
    const list = useAppsStore.getState().list;
    const stray = app('portainer', { managed: false, adoptable: true, workingDir: '/home/jelle/portainer' });
    useAppsStore.setState({ list: list ? { ...list, apps: [...list.apps, stray] } : list });
    api.listApps.mockImplementation(() => Promise.resolve(useAppsStore.getState().list));
    render(<AppsPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Ignore Portainer' }));
    await waitFor(() => expect(api.ignoreApp).toHaveBeenCalledWith('portainer'));

    useAppsStore.setState({ list: list ? { ...list, apps: [...list.apps, { ...stray, ignored: true }] } : list });
    fireEvent.click(await screen.findByRole('button', { name: /Show 1 ignored app/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Stop ignoring Portainer' }));
    await waitFor(() => expect(api.unignoreApp).toHaveBeenCalledWith('portainer'));
  });
});

describe('UpdatesPage', () => {
  it('lists the apps with an update and starts one from Review update', async () => {
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<UpdatesPage />);
    const row = await screen.findByTestId('update-row-immich');
    expect(within(row).getByText('Newer build of v1.2.3')).toBeInTheDocument();
    expect(screen.queryByTestId('update-row-jellyfin')?.closest('[aria-label="Apps with an update"]')).toBeNull();
    fireEvent.click(within(row).getByRole('button', { name: 'Review update of Immich' }));
    const dialog = await screen.findByTestId('review-update');
    expect(within(dialog).getByText('Download')).toBeInTheDocument();
    expect(within(dialog).queryByText('Back up')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Update now/ }));
    await waitFor(() => expect(api.startUpdate).toHaveBeenCalledWith('immich', false));
  });
});

describe('UpdatesPage version moves', () => {
  it('lists an app pinned to a version with a newer one as "0.2.0 → 0.4.15"', async () => {
    const move: UpdateState = { slug: 'immich', policy: 'ask', checkedAt: '2026-10-28T12:00:00Z', available: true, images: [{ service: 'server', image: 'ghcr.io/jessevl/drift:0.2.0', available: true, target: '0.4.15', newer: { patch: '0.2.2', minor: '0.4.15' } }] };
    api.listUpdates.mockResolvedValue({ apps: [move], available: 1 });
    render(<UpdatesPage />);
    const row = await screen.findByTestId('update-row-immich');
    expect(within(row).getByText('0.2.0 → 0.4.15')).toBeInTheDocument();
  });
});

describe('ContainerMenu', () => {
  it('restarts a container through the container endpoint and reads the app again', async () => {
    api.runContainerAction.mockResolvedValue({});
    api.getApp.mockResolvedValue(app('immich'));
    render(<ContainerMenu slug="immich" container={container()} managed onDetails={() => undefined} onShell={() => undefined} onLogs={() => undefined} onNotice={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'server actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Restart' }));
    await waitFor(() => expect(api.runContainerAction).toHaveBeenCalledWith('c1', 'restart'));
  });
});

describe('where the suite is offered', () => {
  it('has its own "Pre-built apps" entry beside New app, and New app lists single apps and Compose only', () => {
    render(<AppsPage />);
    expect(screen.getByRole('link', { name: 'Pre-built apps' })).toHaveAttribute('href', '/apps/prebuilt');
    fireEvent.click(screen.getByRole('button', { name: /New app/ }));
    const ways = within(screen.getByRole('group', { name: 'Ways to add an app' }));
    expect(ways.getByText('From a compose file')).toBeInTheDocument();
    expect(ways.getByText('Single container')).toBeInTheDocument();
    for (const name of ['Harbour', 'Drift', 'Lighthouse', /suite/i]) expect(ways.queryByText(name)).not.toBeInTheDocument();
  });
});
