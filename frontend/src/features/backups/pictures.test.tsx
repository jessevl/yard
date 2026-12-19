/**
 * @file pictures.test.tsx
 * @description The pictures on the Backups screens: the page's head shows the three places with their words and, only while a run goes, the trip; a backup's panel starts with the layers when it has restore points; Overview's Backups card shows the places above its rows and keeps its words.
 * Used by: the test run.
 */
import { render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, BackupsOverview, Destination, RunView } from '@/api';
import { BackupsCard } from '@/features/overview/BackupsCard';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { BackupsPage } from './BackupsPage';
import { JobPanel } from './JobPanel';

const api = vi.hoisted(() => ({
  getBackups: vi.fn(),
  getCoverage: vi.fn(),
  listApps: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: React.ReactNode }) => <a href={href} {...rest}>{children}</a> }));

const recent = new Date(Date.now() - 3_600_000).toISOString();
const run = (over: Partial<RunView> = {}): RunView => ({
  id: 'r1', job: 'b1', destination: 'd2', status: 'succeeded', trigger: 'schedule', startedAt: recent, finishedAt: recent, changedBytes: 1e9, totalBytes: 1e10, duration: 60, restorePoints: 12, snapshots: [], error: '', jobId: 'j', ...over,
});
const dest = (id: string, kind: Destination['kind'], available = true): Destination => ({
  id, name: id === 'd1' ? 'backup-usb' : 'Hetzner', kind, config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: null, available, reason: '', jobs: 1, gone: false, address: '',
});
function job(over: Partial<BackupJob['status']> = {}): BackupJob {
  const ok = run();
  return {
    id: 'b1', name: 'Photos off-site', enabled: true, system: false, sources: { apps: [], folders: ['/mnt/data/family'], settings: false }, destinations: ['d1', 'd2'],
    schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
    status: { running: false, nextRun: '', status: 'succeeded', destinations: [{ destination: 'd1', name: 'backup-usb', last: ok, lastSuccess: ok, waiting: false }, { destination: 'd2', name: 'Hetzner', last: ok, lastSuccess: ok, waiting: false }], ...over },
  };
}
const overview = (jobs: BackupJob[], destinations = [dest('d1', 'usb'), dest('d2', 's3')]): BackupsOverview => ({
  destinations, jobs, uncovered: 0, recoveryKey: { confirmedAt: new Date().toISOString(), cloudDestinations: 1, warning: '' }, pendingRestore: false,
});

function seed(o: BackupsOverview) {
  api.getBackups.mockResolvedValue(o);
  api.getCoverage.mockResolvedValue({ items: [], uncovered: 0 });
  api.listApps.mockResolvedValue({ apps: [], system: [], counts: {}, totals: {} });
  useBackupsStore.setState({ overview: null, coverage: null, disks: [], runs: {}, error: null });
  useAppsStore.setState({ list: null });
}

beforeEach(() => vi.clearAllMocks());
afterEach(() => {
  globalThis.__media = () => false;
});

describe('Backups page head', () => {
  it('shows the three places with their words and no trip when all is calm', async () => {
    seed(overview([job()]));
    render(<BackupsPage />);
    const head = await screen.findByTestId('backups-head');
    expect(within(head).getByText('The box')).toBeInTheDocument();
    expect(within(head).getByText('A disk here')).toBeInTheDocument();
    expect(within(head).getByText('Off-site')).toBeInTheDocument();
    expect(within(head).getAllByText(/^Copy from /)).toHaveLength(2);
    const places = within(head).getByTestId('backup-places');
    expect(places.querySelector('[aria-hidden="true"]')?.className).toContain('h-[88px]');
    expect(head.querySelectorAll('div[aria-hidden="true"]')).toHaveLength(1);
    await waitFor(() => expect(head.querySelectorAll('canvas')).toHaveLength(1));
  });

  it('adds the trip while a run goes,; phone heights are shorter', async () => {
    globalThis.__media = (q: string) => q.includes('max-width');
    seed(overview([job({ running: true })]));
    render(<BackupsPage />);
    const head = await screen.findByTestId('backups-head');
    await waitFor(() => expect(head.querySelectorAll('div[aria-hidden="true"]')).toHaveLength(2));
    expect(head.querySelector('.h-\\[80px\\]')).not.toBeNull();
    expect(head.querySelector('.h-\\[72px\\]')).not.toBeNull();
  });

  it('keeps the empty scene and no head when no destination exists', async () => {
    seed(overview([], []));
    render(<BackupsPage />);
    expect(await screen.findByText('Nothing is backed up yet')).toBeInTheDocument();
    expect(screen.queryByTestId('backups-head')).toBeNull();
  });
});

describe('JobPanel layers', () => {
  const props = { destinations: [dest('d1', 'usb'), dest('d2', 's3')], appNames: {}, running: false, onRun: () => undefined, onStop: () => undefined, onLog: () => undefined, onRestore: () => undefined, onEdit: () => undefined, onGone: () => undefined };

  it('starts with the layers when the backup has restore points, aria-hidden, 200 by 150', async () => {
    const { container } = render(<JobPanel job={job()} {...props} />);
    const box = container.querySelector('[aria-hidden="true"].h-\\[150px\\]') as HTMLElement;
    expect(box.className).toContain('w-[200px]');
    await waitFor(() => expect(box.querySelector('canvas')).not.toBeNull());
    expect(screen.getByText('Restore points')).toBeInTheDocument();
  });

  it('has none for a backup that has not run', () => {
    const fresh = job({ status: 'never', destinations: [{ destination: 'd1', name: 'backup-usb', last: null, lastSuccess: null, waiting: false }] });
    const { container } = render(<JobPanel job={fresh} {...props} />);
    expect(container.querySelector('[aria-hidden="true"].h-\\[150px\\]')).toBeNull();
  });
});

describe('Overview Backups card', () => {
  it('shows the places at 64 px above the rows and keeps the rows', async () => {
    seed(overview([job()]));
    useBackupsStore.setState({ overview: overview([job()]) });
    const { container } = render(<BackupsCard />);
    expect(await screen.findByText('Photos off-site')).toBeInTheDocument();
    expect(container.querySelector('[data-testid="backup-places"] .h-16')).not.toBeNull();
    expect(screen.getByText('Off-site')).toBeInTheDocument();
  });

  it('turns the box light off when apps are listed and none runs', async () => {
    seed(overview([job()]));
    useBackupsStore.setState({ overview: overview([job()]) });
    useAppsStore.setState({ list: { apps: [{ slug: 'a', state: 'stopped' }] } as never });
    render(<BackupsCard />);
    expect(await screen.findByText('No apps running')).toBeInTheDocument();
  });
});
