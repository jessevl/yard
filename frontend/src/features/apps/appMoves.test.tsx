/**
 * @file appMoves.test.tsx
 * @description The pictures of apps arriving and changing sit next to unchanged words: the build above a deploy's status line, the swap above an update's progress (in the card; the Review dialog follows the job as steps), the gate at the head of the Updates page, and the kept version read from History for the app's bay.
 * Used by: the test run.
 */
import { render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, UpdateState } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { AppPicture } from './AppPicture';
import { DeployProgress } from './compose/DeployProgress';
import { ReviewUpdateDialog } from './updates/ReviewUpdateDialog';
import { UpdatesCard } from './updates/UpdatesCard';
import { UpdatesPage } from './updates/UpdatesPage';

const api = vi.hoisted(() => ({
  getJob: vi.fn(),
  getUpdateState: vi.fn(),
  getHistory: vi.fn(),
  listApps: vi.fn(),
  getApp: vi.fn(),
  listUpdates: vi.fn(),
  listAppRoutes: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(patch: Partial<App> = {}): App {
  return { slug: 'immich', name: 'Immich', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 0, usage: null, version: '1', image: 'i', hostNetwork: false, gpu: false, icon: { initials: 'Im', hue: 'blue' }, source: 'compose', ...patch };
}

function state(): UpdateState {
  return { slug: 'immich', policy: 'ask', checkedAt: '2026-10-28T12:00:00Z', available: true, images: [{ service: 'server', image: 'ghcr.io/immich-app/immich-server:v1.131.3', current: 'sha256:aaaaaaaaaaaaaaaa', latest: 'sha256:bbbbbbbbbbbbbbbb', available: true, newer: {} }] };
}

function job(patch: Record<string, unknown> = {}) {
  return { id: 'j1', kind: 'app.update', resource: 'app:immich', status: 'running', progress: 30, message: 'Downloading new images', actor: '', error: '', created: '', started: '', finished: '', ...patch };
}

const box = (el: HTMLElement, height: string) => el.querySelector(`[aria-hidden="true"][class*="${height}"]`);

beforeEach(() => {
  vi.clearAllMocks();
  useUpdatesStore.setState({ states: {}, history: {}, historyError: {}, runs: {}, checking: {}, checkError: {}, routes: null, allError: null });
  useJobsStore.setState({ jobs: {}, actions: {} });
  useAppsStore.setState({ list: null, detail: {} });
  api.getJob.mockResolvedValue(job());
  api.getHistory.mockResolvedValue([]);
  api.getUpdateState.mockResolvedValue(state());
  api.listUpdates.mockResolvedValue({ apps: [], available: 0 });
  api.listApps.mockResolvedValue({ apps: [], system: [], counts: {}, totals: {} });
});
afterEach(() => {
  globalThis.__media = () => false;
});

describe('DeployProgress', () => {
  const open = () => render(<DeployProgress jobId="j1" compose="services: {}" title="Deploying Drift" onOpen={() => undefined} onBack={() => undefined} />);

  it('puts a 170 px picture above the unchanged status line', async () => {
    api.getJob.mockResolvedValue(job({ kind: 'app.deploy', progress: 20 }));
    open();
    const status = await screen.findByTestId('deploy-status');
    expect(status).toHaveAttribute('role', 'status');
    expect(status).toHaveTextContent('Working');
    const picture = document.querySelector('[aria-hidden="true"][class*="h-[170px]"]');
    expect(picture).not.toBeNull();
    expect(picture?.compareDocumentPosition(status)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it('is 140 px high on a phone', async () => {
    globalThis.__media = (q) => q.includes('max-width');
    open();
    await screen.findByTestId('deploy-status');
    expect(document.querySelector('[aria-hidden="true"][class*="h-[140px]"]')).not.toBeNull();
  });
});

describe('the swap', () => {
  it('shows above the progress words of a running update in the card, which stay', async () => {
    useUpdatesStore.setState({ runs: { immich: { kind: 'update', jobId: 'j1', error: null } } });
    render(<UpdatesCard app={app({ updateAvailable: true })} />);
    const run = await screen.findByTestId('update-run');
    await waitFor(() => expect(run).toHaveTextContent('Updating Immich · Downloading new images'));
    expect(run).toHaveAttribute('role', 'status');
    expect(box(run, 'h-[170px]')).not.toBeNull();
  });

  it('is followed as steps in the Review dialog once it follows a job, the picture staying in the card', async () => {
    useUpdatesStore.setState({ runs: { immich: { kind: 'update', jobId: 'j1', error: null } } });
    render(<ReviewUpdateDialog slug="immich" name="Immich" state={state()} onClose={() => undefined} />);
    const steps = await screen.findByRole('list', { name: 'Update progress' });
    expect(within(steps).getByText('Downloading')).toBeInTheDocument();
    expect(screen.queryByTestId('update-run')).not.toBeInTheDocument();
  });

  it('is not drawn when the update could not start', async () => {
    useUpdatesStore.setState({ runs: { immich: { kind: 'update', jobId: null, error: 'No.' } } });
    render(<UpdatesCard app={app()} />);
    const run = await screen.findByTestId('update-run');
    expect(run).toHaveTextContent('Could not start');
    expect(box(run, 'h-[170px]')).toBeNull();
  });
});

describe('UpdatesPage', () => {
  it('has the gate at its head, with the page words unchanged', async () => {
    api.listUpdates.mockResolvedValue({ apps: [], available: 0 });
    render(<UpdatesPage />);
    const page = await screen.findByTestId('updates-page');
    expect(box(page, 'h-[72px]')).not.toBeNull();
    expect(await screen.findByText('Nothing to update')).toBeInTheDocument();
  });
});

describe('AppPicture', () => {
  it('reads the History of a managed app for the version it keeps', async () => {
    render(<AppPicture app={app()} />);
    await waitFor(() => expect(api.getHistory).toHaveBeenCalledWith('immich'));
  });

  it('does not ask for the History of an app Yard does not manage', async () => {
    render(<AppPicture app={app({ managed: false })} />);
    await screen.findByTestId('app-picture');
    expect(api.getHistory).not.toHaveBeenCalled();
  });

  it('uses History that is already loaded instead of reading it again', async () => {
    useUpdatesStore.setState({ history: { immich: [] } });
    render(<AppPicture app={app()} />);
    await screen.findByTestId('app-picture');
    expect(api.getHistory).not.toHaveBeenCalled();
    expect(within(screen.getByTestId('app-picture')).getByRole('img')).toBeInTheDocument();
  });
});
