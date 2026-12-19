/**
 * @file updates.test.tsx
 * @description Updates on App detail and History: the card shows what a check found with an "Update now" that starts the job, the policy control saves and explains, a finished rollback says the old images are back, the History tab lists runs and a manual rollback asks first and sends the chosen version, and the apps list shows the route name (else the port).
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, Container, HistoryRun, ImageUpdate, UpdateState } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { OpenAt } from '../appParts';
import { HistoryTab } from './HistoryTab';
import { UpdatesCard } from './UpdatesCard';

const api = vi.hoisted(() => ({
  getUpdateState: vi.fn(),
  checkUpdates: vi.fn(),
  setUpdatePolicy: vi.fn(),
  skipUpdate: vi.fn(),
  startUpdate: vi.fn(),
  startRollback: vi.fn(),
  getHistory: vi.fn(),
  listAppRoutes: vi.fn(),
  getApp: vi.fn(),
  listApps: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(patch: Partial<App> = {}): App {
  return { slug: 'immich', name: 'Immich', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 0, usage: null, webPort: 2283, version: '1', image: 'i', hostNetwork: false, gpu: false, icon: { initials: 'Im', hue: 'blue' }, source: 'compose', ...patch };
}

function state(patch: Partial<UpdateState> = {}): UpdateState {
  return {
    slug: 'immich',
    policy: 'ask',
    checkedAt: '2026-10-28T12:00:00Z',
    available: true,
    images: [{ service: 'server', image: 'ghcr.io/immich-app/immich-server:v1.131.3', current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb', available: true, newer: { minor: 'v1.132.0' }, notes: 'https://github.com/immich-app/immich' }],
    ...patch,
  };
}

function run(patch: Partial<HistoryRun> = {}): HistoryRun {
  const img = (tag: string, digest: string) => ({ service: 'server', image: `ghcr.io/immich-app/immich-server:${tag}`, imageId: 'sha256:id', digest });
  return { id: 'h1', slug: 'immich', kind: 'update', result: 'updated', from: [img('v1.131.2', 'sha256:111111111111aaaa')], to: [img('v1.131.3', 'sha256:222222222222bbbb')], restorePoint: '', healthy: true, createdBy: 'schedule:updates', jobId: 'j9', created: '2026-10-28 03:10:41.120Z', started: '', finished: '', canRollback: true, ...patch };
}

function job(patch: Record<string, unknown> = {}) {
  return { id: 'j1', kind: 'app.update', resource: 'app:immich', status: 'running', progress: 30, message: 'Pulling images', actor: '', error: '', created: '', started: '', finished: '', ...patch };
}

beforeEach(() => {
  vi.clearAllMocks();
  useUpdatesStore.setState({ states: {}, history: {}, historyError: {}, runs: {}, checking: {}, checkError: {}, routes: null });
  useJobsStore.setState({ jobs: {}, actions: {} });
  useAppsStore.setState({ list: null, detail: {} });
  api.getJob.mockResolvedValue(job());
  api.getApp.mockResolvedValue(app());
  api.listApps.mockResolvedValue({ apps: [], system: [], counts: {}, totals: {} });
  api.getHistory.mockResolvedValue([]);
});

describe('Update all', () => {
  it('updates one after the other and stops at the first failure', async () => {
    api.startUpdate.mockResolvedValueOnce({ jobId: 'j1' }).mockResolvedValueOnce({ jobId: 'j2' });
    api.getJob.mockResolvedValueOnce(job({ status: 'succeeded' })).mockResolvedValueOnce(job({ status: 'failed' }));
    await useUpdatesStore.getState().updateAll(['a', 'b', 'c'], 1);
    expect(api.startUpdate.mock.calls.map((c) => c[0])).toEqual(['a', 'b']);
    expect(useUpdatesStore.getState().allStopped).toContain('b did not update');
    expect(useUpdatesStore.getState().allStopped).toContain('left the other app alone');
    expect(useUpdatesStore.getState().queue).toEqual([]);
  });
});

describe('UpdatesCard', () => {
  it('shows what the check found and the notes link, and starts the update', async () => {
    api.getUpdateState.mockResolvedValue(state());
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<UpdatesCard app={app({ updateAvailable: true })} />);
    const row = await screen.findByTestId('update-image-server');
    expect(row).toHaveTextContent('Update available');
    expect(row).not.toHaveTextContent('Yard does not switch tags');
    expect(within(row).getByRole('link', { name: /What’s new/ })).toHaveAttribute('href', 'https://github.com/immich-app/immich');
    fireEvent.click(screen.getByRole('button', { name: 'Update now' }));
    await waitFor(() => expect(api.startUpdate).toHaveBeenCalledWith('immich', false));
    expect(await screen.findByTestId('update-run')).toHaveTextContent('Updating Immich · Pulling images');
    expect(screen.getByRole('button', { name: 'Update now' })).toBeDisabled();
  });

  it('headlines a version move and starts the major update only from its own button', async () => {
    const move: ImageUpdate = { service: 'server', image: 'ghcr.io/jessevl/drift:0.2.0', available: true, target: '0.4.15', major: '1.0.0', newer: { minor: '0.4.15', major: '1.0.0' }, notes: 'https://github.com/jessevl/drift/releases' };
    api.getUpdateState.mockResolvedValue(state({ images: [move] }));
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<UpdatesCard app={app({ updateAvailable: true })} />);
    const row = await screen.findByTestId('update-image-server');
    expect(row).toHaveTextContent('Version 0.2.0 → 0.4.15 is out');
    expect(within(screen.getByTestId('major-server')).getByText(/Newer major version/)).toHaveTextContent('Newer major version 1.0.0: read What’s new first.');
    fireEvent.click(screen.getByRole('button', { name: 'Update Immich to major version 1.0.0' }));
    await waitFor(() => expect(api.startUpdate).toHaveBeenCalledWith('immich', true));
  });

  it('offers a major that is the only newer version without an Update now', async () => {
    const only: ImageUpdate = { service: 'server', image: 'ghcr.io/x/y:0.2.0', available: false, major: '1.0.0', newer: { major: '1.0.0' } };
    api.getUpdateState.mockResolvedValue(state({ available: false, images: [only] }));
    render(<UpdatesCard app={app()} />);
    expect(await screen.findByTestId('major-server')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Update now' })).not.toBeInTheDocument();
  });

  it('says plainly when an update was rolled back', async () => {
    api.getUpdateState.mockResolvedValue(state());
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    api.getJob.mockResolvedValue(job({ status: 'failed', error: 'server stayed unhealthy; rolled back' }));
    api.getHistory.mockResolvedValue([run({ jobId: 'j1', result: 'rolled_back', healthy: true })]);
    render(<UpdatesCard app={app()} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Update now' }));
    const notice = await screen.findByText(/put the old images back/);
    expect(notice).toHaveTextContent('Rolled back.');
    expect(notice).toHaveTextContent('server stayed unhealthy; rolled back');
  });

  it('checks now and saves the policy with its explanation', async () => {
    api.getUpdateState.mockResolvedValue(state({ available: false, images: [], policy: 'ask' }));
    api.checkUpdates.mockResolvedValue({ apps: [state({ available: false, images: [] })], available: 0 });
    api.setUpdatePolicy.mockResolvedValue(state({ policy: 'patch' }));
    render(<UpdatesCard app={app()} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Check now' }));
    await waitFor(() => expect(api.checkUpdates).toHaveBeenCalledWith('immich'));
    expect(screen.getByTestId('policy-text')).toHaveTextContent('until you press Update now');
    fireEvent.click(screen.getByRole('button', { name: 'Patches only' }));
    await waitFor(() => expect(api.setUpdatePolicy).toHaveBeenCalledWith('immich', 'patch'));
    await waitFor(() => expect(screen.getByTestId('policy-text')).toHaveTextContent('two version numbers'));
  });

  it('skips this version and undoes it', async () => {
    const skippedImage = { ...state().images[0] as ImageUpdate, available: false, skippedVersion: true };
    api.getUpdateState.mockResolvedValue(state());
    api.skipUpdate.mockResolvedValueOnce(state({ available: false, images: [skippedImage] })).mockResolvedValueOnce(state());
    render(<UpdatesCard app={app({ updateAvailable: true })} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Skip this version' }));
    await waitFor(() => expect(api.skipUpdate).toHaveBeenCalledWith('immich', true));
    expect(await screen.findByTestId('update-image-server')).toHaveTextContent('Skipped');
    expect(screen.queryByRole('button', { name: 'Update now' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Undo skip' }));
    await waitFor(() => expect(api.skipUpdate).toHaveBeenCalledWith('immich', false));
    expect(await screen.findByTestId('update-image-server')).toHaveTextContent('Update available');
  });

  it('does not offer a policy to an app without a record', async () => {
    api.getUpdateState.mockResolvedValue(state({ available: false, images: [] }));
    render(<UpdatesCard app={app({ source: undefined })} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Off' }));
    expect(api.setUpdatePolicy).not.toHaveBeenCalled();
    expect(screen.getByTestId('policy-text')).toHaveTextContent('Adopt this app');
  });
});

describe('HistoryTab', () => {
  it('lists runs and rolls back only after confirmation, sending the chosen version', async () => {
    api.getHistory.mockResolvedValue([run(), run({ id: 'h0', result: 'rolled_back', healthy: true, canRollback: false })]);
    api.startRollback.mockResolvedValue({ jobId: 'j2' });
    api.getJob.mockResolvedValue(job({ id: 'j2', kind: 'app.rollback', message: 'Recreating' }));
    render(<HistoryTab app={app()} />);
    const row = await screen.findByTestId('history-h1');
    expect(row).toHaveTextContent('Updated');
    expect(row).toHaveTextContent('Nightly schedule');
    expect(row).toHaveTextContent('v1.131.2');
    expect(screen.getByTestId('history-h0')).toHaveTextContent('Rolled back');
    expect(screen.getAllByRole('button', { name: /Roll back to the images/ })).toHaveLength(1);

    fireEvent.click(screen.getByRole('button', { name: /Roll back to the images/ }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Images only');
    expect(dialog).toHaveTextContent('No backup was made before this update');
    expect(api.startRollback).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Roll back Immich' }));
    await waitFor(() => expect(api.startRollback).toHaveBeenCalledWith('immich', 'h1', false));
    expect(await screen.findByTestId('job-summary')).toHaveTextContent('Rolling back Immich');
  });

  it('offers to restore the data from the pre-update backup, on by default, and sends the choice', async () => {
    api.getHistory.mockResolvedValue([run({ restorePoint: 'd1:abc123' })]);
    api.startRollback.mockResolvedValue({ jobId: 'j2' });
    api.getJob.mockResolvedValue(job({ id: 'j2', kind: 'app.rollback', message: 'Recreating' }));
    render(<HistoryTab app={app()} />);
    fireEvent.click(await screen.findByRole('button', { name: /Roll back to the images/ }));
    const dialog = await screen.findByRole('dialog');
    const box = screen.getByRole('checkbox', { name: /Also restore the data from before the update/ });
    expect(box).toBeChecked();
    expect(dialog).toHaveTextContent('Anything saved in Immich since is lost');
    fireEvent.click(box);
    fireEvent.click(screen.getByRole('button', { name: 'Roll back Immich' }));
    await waitFor(() => expect(api.startRollback).toHaveBeenCalledWith('immich', 'h1', false));
  });

  it('says so when nothing has changed yet', async () => {
    render(<HistoryTab app={app()} />);
    expect(await screen.findByText('Nothing has changed yet')).toBeInTheDocument();
  });
});

describe('OpenAt', () => {
  it('links to the name under the home domain, with .local as the fallback', () => {
    useUpdatesStore.setState({ routes: { immich: [{ id: 'r1', host: 'photos.local', domainHost: 'photos.home.example.com', app: 'immich', target: 'immich:2283', home: true, tailnet: false, public: false, problem: '' }] } });
    render(<OpenAt app={app()} />);
    expect(screen.getByRole('link')).toHaveAttribute('href', 'https://photos.home.example.com');
    expect(screen.getByRole('link')).toHaveTextContent('photos.home.example.com');
  });

  it('shows the route name when the app has one, else the port', () => {
    useUpdatesStore.setState({ routes: { immich: [{ id: 'r1', host: 'photos.local', app: 'immich', target: 'immich:2283', home: true, tailnet: false, public: false, problem: '' }] } });
    const { unmount } = render(<OpenAt app={app()} />);
    expect(screen.getByRole('link')).toHaveAttribute('href', 'https://photos.local');
    expect(screen.getByRole('link')).toHaveTextContent('photos.local');
    unmount();
    useUpdatesStore.setState({ routes: {} });
    const published = (loopback: boolean) => [{ ports: [{ private: 2283, public: 2283, proto: 'tcp', loopback }] } as unknown as Container];
    const second = render(<OpenAt app={app({ containers: published(false) })} />);
    expect(screen.getByRole('link')).toHaveTextContent(':2283');
    second.unmount();
    // Published on 127.0.0.1 only (the suite apps): nothing to open from another machine.
    render(<OpenAt app={app({ containers: published(true) })} />);
    expect(screen.queryByRole('link')).toBeNull();
  });
});
