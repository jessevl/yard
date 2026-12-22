/**
 * @file reviewUpdate.test.tsx
 * @description The update dialog as steps: the review lists the changing images and the four steps (Back up only with a backup destination), Not now closes and Update now starts the job; while it runs the finished steps are done and the current one shows each container's health; a rollback ends in "Went back to <old>" with the logs link.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, BackupsOverview, Container, UpdateState } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { ReviewUpdateDialog } from './ReviewUpdateDialog';

const api = vi.hoisted(() => ({
  getJob: vi.fn(),
  startUpdate: vi.fn(),
  getApp: vi.fn(),
  listApps: vi.fn(),
  getHistory: vi.fn(),
  getBackups: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function container(service: string, patch: Partial<Container> = {}): Container {
  return { id: service, name: `drift-${service}-1`, service, image: 'img', condition: 'running', state: 'running', status: 'Up', health: 'healthy', exitCode: 0, oomKilled: false, restartCount: 0, created: '', ports: [], usage: null, ...patch };
}

function drift(containers: Container[]): App {
  return { slug: 'drift', name: 'Drift', managed: true, kind: 'compose', adoptable: false, state: 'running', containers, healthy: containers.length, usage: null, version: '2.4.1', image: 'ghcr.io/jessevl/drift:2.4.1', hostNetwork: false, gpu: false, icon: { initials: 'Dr', hue: 'orange' }, source: 'compose' };
}

const state: UpdateState = {
  slug: 'drift',
  policy: 'ask',
  checkedAt: '2026-11-02T12:00:00Z',
  available: true,
  images: [
    { service: 'drift', image: 'ghcr.io/jessevl/drift:2.4.1', current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb', available: true, newer: {}, currentVersion: '2.4.1', latestVersion: '2.5.0', notes: 'https://example.org/notes' },
    { service: 'redis', image: 'valkey:8', available: false, newer: {} },
  ],
};

const job = (patch: Record<string, unknown> = {}) => ({ id: 'j1', kind: 'app.update', resource: 'app:drift', status: 'running', progress: 8, message: 'Downloading new images', actor: '', error: '', created: '', started: '', finished: '', ...patch });

beforeEach(() => {
  vi.clearAllMocks();
  useUpdatesStore.setState({ states: {}, history: {}, runs: {}, checking: {}, checkError: {}, routes: {} });
  useJobsStore.setState({ jobs: {}, actions: {} });
  useAppsStore.setState({ list: null, detail: { drift: drift([container('drift'), container('redis', { health: 'starting' })]) } });
  useBackupsStore.setState({ overview: { destinations: [{ id: 'd1', name: 'backup-usb' }] } as unknown as BackupsOverview });
  api.getJob.mockResolvedValue(job());
  api.getHistory.mockResolvedValue([]);
  api.getApp.mockResolvedValue(drift([container('drift')]));
  api.listApps.mockResolvedValue({ apps: [], system: [], counts: {}, totals: {} });
});

describe('the review', () => {
  it('lists what changes, what stays the same and the four steps, and starts on Update now', async () => {
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    expect(screen.getByRole('dialog')).toHaveTextContent('Update Drift');
    expect(within(screen.getByTestId('review-drift')).getByText('2.4.1 → 2.5.0')).toBeInTheDocument();
    expect(screen.getByTestId('review-drift')).toHaveTextContent('aaaaaaaaaaaa → bbbbbbbbbbbb');
    expect(screen.getByText('Same')).toBeInTheDocument();
    const steps = screen.getByRole('list', { name: 'What Yard does' });
    expect(within(steps).getAllByRole('listitem').map((li) => li.querySelector('p')?.textContent)).toEqual(['Back up', 'Download', 'Swap in', 'Check it is healthy']);
    expect(screen.getByRole('link', { name: /What’s new/ })).toHaveAttribute('href', 'https://example.org/notes');
    fireEvent.click(screen.getByRole('button', { name: 'Update now' }));
    await waitFor(() => expect(api.startUpdate).toHaveBeenCalledWith('drift', false));
  });

  it('shows a version move as 0.2.0 → 0.4.15 and keeps the major behind its own button', async () => {
    const move: UpdateState = { ...state, images: [{ service: 'drift', image: 'ghcr.io/jessevl/drift:0.2.0', available: true, target: '0.4.15', major: '1.0.0', newer: { minor: '0.4.15', major: '1.0.0' } }] };
    api.startUpdate.mockResolvedValue({ jobId: 'j1' });
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={move} onClose={() => undefined} />);
    expect(screen.getByTestId('review-drift')).toHaveTextContent('0.2.0 → 0.4.15');
    expect(screen.getByTestId('review-drift')).toHaveTextContent('changes the tag in the compose file to 0.4.15');
    expect(screen.getByTestId('major-drift')).toHaveTextContent('Newer major version 1.0.0: read What’s new first.');
    fireEvent.click(screen.getByRole('button', { name: 'Update Drift to major version 1.0.0' }));
    await waitFor(() => expect(api.startUpdate).toHaveBeenCalledWith('drift', true));
  });

  it('leaves the Back up step out when no destination is set up', () => {
    useBackupsStore.setState({ overview: { destinations: [] } as unknown as BackupsOverview });
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    const steps = screen.getByRole('list', { name: 'What Yard does' });
    expect(within(steps).queryByText('Back up')).not.toBeInTheDocument();
    expect(within(steps).getAllByRole('listitem')).toHaveLength(3);
  });

  it('closes with Not now without starting anything', () => {
    const onClose = vi.fn();
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={onClose} />);
    fireEvent.click(screen.getByRole('button', { name: 'Not now' }));
    expect(onClose).toHaveBeenCalled();
    expect(api.startUpdate).not.toHaveBeenCalled();
  });
});

describe('the same dialog while it runs', () => {
  beforeEach(() => useUpdatesStore.setState({ runs: { drift: { kind: 'update', jobId: 'j1', error: null } } }));

  it('shows the backup done, the download current with a bar, and the rest to do', async () => {
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    const steps = await screen.findByRole('list', { name: 'Update progress' });
    await within(steps).findByText('Backed up');
    expect(within(steps).getByText('Downloading')).toBeInTheDocument();
    expect(within(steps).getByRole('progressbar')).toHaveAttribute('aria-valuenow', '8');
    expect(screen.getByRole('dialog')).toHaveTextContent('Closing this does not stop the update.');
  });

  it('shows each container health as a word once it checks health', async () => {
    api.getJob.mockResolvedValue(job({ progress: 50, message: 'Restarting with the new images' }));
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    const steps = await screen.findByRole('list', { name: 'Update progress' });
    await within(steps).findByText('Checking it is healthy');
    expect(within(steps).getByText('Swapped in')).toBeInTheDocument();
    expect(within(steps).getByText('Healthy')).toBeInTheDocument();
    expect(within(steps).getByText('Starting')).toBeInTheDocument();
  });

  it('ends a rollback with "Went back to" the old version in words and a link to the logs', async () => {
    api.getJob.mockResolvedValue(job({ status: 'failed', progress: 75, message: 'Going back to the previous images', error: 'redis stayed unhealthy' }));
    api.getHistory.mockResolvedValue([{ jobId: 'j1', result: 'rolled_back' }]);
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    expect(await screen.findByText('Went back to 2.4.1')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the logs' })).toHaveAttribute('href', '/logs?app=drift');
  });

  it.each([
    'update failed and so did the rollback: no space left',
    'update failed, images are back but the backup did not restore: disk missing',
  ])('shows a failed rollback and the reason: %s', async (error) => {
    api.getJob.mockResolvedValue(job({ status: 'failed', progress: 75, message: 'Going back to the previous images', error }));
    api.getHistory.mockResolvedValue([{ jobId: 'other', result: 'rolled_back' }, { jobId: 'j1', result: 'rollback_failed' }]);
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    expect(await screen.findByText('Rollback failed')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent(error);
    expect(screen.queryByText(/Went back|runs as before/)).toBeNull();
    expect(screen.getByRole('link', { name: 'Open the logs' })).toHaveAttribute('href', '/logs?app=drift');
  });

  it('does not infer recovery from progress when this job has no history', async () => {
    api.getJob.mockResolvedValue(job({ status: 'failed', progress: 75, message: 'Going back to the previous images', error: 'Yard restarted' }));
    api.getHistory.mockResolvedValue([{ jobId: 'other', result: 'rolled_back' }]);
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Yard restarted');
    await waitFor(() => expect(useUpdatesStore.getState().history.drift).toHaveLength(1));
    expect(screen.queryByText(/Went back|runs as before/)).toBeNull();
  });

  it('says in red where an update that failed before changing anything stopped', async () => {
    api.getJob.mockResolvedValue(job({ status: 'failed', progress: 3, message: 'Backing up before the update', error: 'backup before the update: disk full' }));
    render(<ReviewUpdateDialog slug="drift" name="Drift" state={state} onClose={() => undefined} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('backup before the update: disk full');
  });
});
