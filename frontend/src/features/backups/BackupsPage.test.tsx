/**
 * @file BackupsPage.test.tsx
 * @description Backups screens against a mocked API: a failed backup shows its reason in plain words with Retry and Log; a running backup offers Stop and a stopped run says Stopped; Skip and Add act on coverage in the "Not backed up" list; the destination dialog tests on save and shows the storage's answer; the recovery key is fetched only on Show and dropped on Hide; the restore panel needs the app's slug for an app and `overwrite` for files in place, and a folder restore sends its target; the Overview card puts a failure first.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, BackupsOverview, Destination, RunView } from '@/api';
import { BackupsCard } from '@/features/overview/BackupsCard';
import { useBackupsStore } from '@/stores/backupsStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useRecoveryKeyStore } from '@/stores/recoveryKeyStore';
import { useRestoreStore } from '@/stores/restoreStore';
import { BackupsPage } from './BackupsPage';
import { DestinationDialog } from './DestinationDialog';
import { RestorePanel } from './RestorePanel';

const api = vi.hoisted(() => ({
  getBackups: vi.fn(),
  getCoverage: vi.fn(),
  ignoreCoverage: vi.fn(),
  runJob: vi.fn(),
  saveDestination: vi.fn(),
  getRecoveryKey: vi.fn(),
  confirmRecoveryKey: vi.fn(),
  listRestorePoints: vi.fn(),
  browseRestorePoint: vi.fn(),
  restoreApp: vi.fn(),
  restoreFiles: vi.fn(),
  listBackupDisks: vi.fn(),
  listApps: vi.fn(),
  getJob: vi.fn(),
  cancelJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const failedRun: RunView = {
  id: 'r1', job: 'b1', destination: 'd2', status: 'failed', trigger: 'schedule', startedAt: '2026-10-29T01:42:00Z', finishedAt: '2026-10-29T01:43:00Z',
  changedBytes: 0, totalBytes: 0, duration: 60, restorePoints: 12, snapshots: [], error: 'Hetzner Object Storage answered “too many requests”.', jobId: 'job-r1',
};
const okRun: RunView = { ...failedRun, id: 'r2', destination: 'd1', status: 'succeeded', error: '', changedBytes: 2_100_000_000, duration: 360, restorePoints: 41, jobId: 'job-r2' };

const usb: Destination = { id: 'd1', name: 'backup-usb', kind: 'usb', config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: { bytes: 2_600_000_000_000, snapshots: 41, at: '' }, available: false, reason: '', jobs: 1, gone: false, address: '/mnt/usb/yard-backup' };
const cloud: Destination = { ...usb, id: 'd2', name: 'Hetzner', kind: 's3', hasCredentials: true, available: true, lastCheck: { at: '2026-10-12T03:00:00Z', ok: true, errors: 0, subset: 5 }, address: 'https://fsn1/bucket/yard' };

function job(over: Partial<BackupJob> = {}): BackupJob {
  return {
    id: 'b1', name: 'Photos off-site', enabled: true, system: false,
    sources: { apps: [{ slug: 'immich', consistency: 'auto' }], folders: ['/mnt/data/family'], settings: false },
    destinations: ['d1', 'd2'], schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
    status: { running: false, nextRun: '2026-10-30T02:00:00Z', status: 'failed', destinations: [{ destination: 'd2', name: 'Hetzner', last: failedRun, lastSuccess: null, waiting: false }, { destination: 'd1', name: 'backup-usb', last: okRun, lastSuccess: okRun, waiting: false }] },
    ...over,
  };
}

function overview(over: Partial<BackupsOverview> = {}): BackupsOverview {
  return { destinations: [usb, cloud], jobs: [job()], uncovered: 1, recoveryKey: { confirmedAt: null, cloudDestinations: 1, warning: 'Without the recovery key, cloud backups cannot be read.' }, pendingRestore: false, ...over };
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getBackups.mockResolvedValue(overview());
  api.getCoverage.mockResolvedValue({ items: [{ kind: 'folder', ref: '/mnt/media', name: 'Media', jobs: [], covered: false, ignored: false }], uncovered: 1 });
  api.listApps.mockResolvedValue({ apps: [{ slug: 'immich', name: 'Immich', managed: true }], system: [], counts: { all: 1 }, totals: { containers: 0 } });
  api.listBackupDisks.mockResolvedValue([{ serial: 'S1', label: 'BACKUP', model: 'WD', mount: '/mnt/b', sizeBytes: 1, freeBytes: 1 }]);
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'backup.run', resource: '', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' });
  useBackupsStore.setState({ overview: null, coverage: null, disks: [], runs: {}, error: null });
  useRecoveryKeyStore.setState({ shown: null, error: null });
  useRestoreStore.setState({ points: null, files: null, dir: '', error: null });
});

describe('BackupsPage', () => {
  it('offers Stop on a running backup and stops its run through the jobs API', async () => {
    const running = job({ status: { ...job().status, running: true, jobId: 'job-run' } });
    api.getBackups.mockResolvedValue(overview({ jobs: [running] }));
    api.cancelJob.mockResolvedValue({});
    render(<BackupsPage />);
    const row = await screen.findByTestId('job-b1');
    expect(within(row).queryByRole('button', { name: /Run Photos off-site now/ })).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole('button', { name: 'Stop Photos off-site' }));
    await waitFor(() => expect(api.cancelJob).toHaveBeenCalledWith('job-run'));
  });

  it('says Stopped, not Failed, for a run a person stopped', async () => {
    const stopped: RunView = { ...okRun, status: 'cancelled', error: 'Stopped before it finished.' };
    api.getBackups.mockResolvedValue(overview({ jobs: [job({ destinations: ['d1'], status: { running: false, nextRun: '', status: 'cancelled', destinations: [{ destination: 'd1', name: 'backup-usb', last: stopped, lastSuccess: okRun, waiting: false }] } })] }));
    render(<BackupsPage />);
    const row = await screen.findByTestId('job-b1');
    expect(within(row).getAllByText('Stopped').length).toBeGreaterThan(0);
    expect(within(row).queryByText('Failed')).not.toBeInTheDocument();
    expect(within(row).getByRole('button', { name: 'Run Photos off-site now' })).toBeEnabled();
  });

  it('shows a failed backup with its reason, Retry and Log, and retries through the API', async () => {
    api.runJob.mockResolvedValue({ jobId: 'j1' });
    render(<BackupsPage />);
    const row = await screen.findByTestId('job-b1');
    expect(within(row).getByText('1 of 2 places failed')).toBeInTheDocument();
    expect(within(row).getByText(/too many requests/)).toBeInTheDocument();
    expect(within(row).getByText(/41 restore points/)).toBeInTheDocument();
    expect(within(row).getByRole('button', { name: 'Log of Photos off-site' })).toBeInTheDocument();
    fireEvent.click(within(row).getByRole('button', { name: /Try again: run Photos off-site now/ }));
    await waitFor(() => expect(api.runJob).toHaveBeenCalledWith('b1', undefined));
    expect(await screen.findByRole('dialog')).toHaveTextContent('Running Photos off-site');
  });

  it('with no destination shows the dashed backups scene and keeps its action', async () => {
    api.getBackups.mockResolvedValue(overview({ destinations: [], jobs: [] }));
    render(<BackupsPage />);
    expect(await screen.findByText('Nothing is backed up yet')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Add a destination' })).toBeInTheDocument();
    expect(document.querySelector('[data-empty-own]')).not.toBeNull();
  });

  it('says a USB disk that is not attached is waiting, not failed', async () => {
    render(<BackupsPage />);
    const card = await screen.findByRole('region', { name: 'backup-usb' });
    expect(within(card).getByText('Not attached')).toBeInTheDocument();
    expect(within(card).getByText(/catches up on missed runs/)).toBeInTheDocument();
  });

  it('shows a brand-new destination, which the server sends without a check or usage, as not checked yet', async () => {
    const fresh = { id: 'd9', name: 'Fresh disk', kind: 'local', config: { path: '/mnt/fresh' }, hasCredentials: false, ownPassword: false, initialisedAt: '', available: true, reason: '', jobs: 0, gone: false, address: '/mnt/fresh' } as Destination;
    api.getBackups.mockResolvedValue(overview({ destinations: [fresh], jobs: [] }));
    render(<BackupsPage />);
    const card = await screen.findByRole('region', { name: 'Fresh disk' });
    expect(within(card).getByText('Not checked yet')).toBeInTheDocument();
    expect(within(card).getByText('Nothing stored yet')).toBeInTheDocument();
    expect(screen.queryByText(/Something went wrong/)).toBeNull();
  });

  it('sets uncovered things aside with Skip and asks again with Change', async () => {
    api.ignoreCoverage.mockResolvedValue({ items: [], uncovered: 0 });
    render(<BackupsPage />);
    const banner = await screen.findByRole('region', { name: 'Not backed up' });
    expect(banner).toHaveTextContent('Media');
    fireEvent.click(within(banner).getByRole('button', { name: 'Skip Media' }));
    await waitFor(() => expect(api.ignoreCoverage).toHaveBeenCalledWith('folder', '/mnt/media', true));
  });

  it('shows the first four uncovered places and Show N more opens the rest', async () => {
    const folder = (n: number) => ({ kind: 'folder' as const, ref: `/mnt/f${n}`, name: `Folder ${n}`, jobs: [], covered: false, ignored: false });
    api.getCoverage.mockResolvedValue({ items: [1, 2, 3, 4, 5, 6].map(folder), uncovered: 6 });
    render(<BackupsPage />);
    const banner = await screen.findByRole('region', { name: 'Not backed up' });
    expect(within(banner).getAllByRole('listitem')).toHaveLength(4);
    const more = within(banner).getByRole('button', { name: 'Show 2 more' });
    expect(more).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(more);
    expect(within(banner).getAllByRole('listitem')).toHaveLength(6);
    fireEvent.click(within(banner).getByRole('button', { name: 'Show fewer' }));
    expect(within(banner).getAllByRole('listitem')).toHaveLength(4);
  });

  it('lists what was skipped on its own and Change asks again', async () => {
    api.getCoverage.mockResolvedValue({ items: [{ kind: 'folder', ref: '/mnt/tv', name: 'TV', jobs: [], covered: false, ignored: true }], uncovered: 0 });
    api.ignoreCoverage.mockResolvedValue({ items: [], uncovered: 0 });
    render(<BackupsPage />);
    const skipped = await screen.findByRole('region', { name: 'Skipped, by your choice' });
    expect(skipped).toHaveTextContent('TV');
    expect(screen.queryByRole('region', { name: 'Not backed up' })).toBeNull();
    fireEvent.click(within(skipped).getByRole('button', { name: /Change TV/ }));
    await waitFor(() => expect(api.ignoreCoverage).toHaveBeenCalledWith('folder', '/mnt/tv', false));
  });

  it('opens a new backup with the uncovered folder already chosen', async () => {
    render(<BackupsPage />);
    const banner = await screen.findByRole('region', { name: 'Not backed up' });
    fireEvent.click(within(banner).getByRole('button', { name: 'Add Media to a backup' }));
    const form = await screen.findByRole('form', { name: 'Backup' });
    expect(within(form).getByLabelText(/full path/)).toHaveValue('/mnt/media');
  });

  it('fetches the recovery key only on Show and drops it on Hide', async () => {
    api.getRecoveryKey.mockResolvedValue({ key: 'ABCDE-FGHIJ-KLMNO', confirmedAt: null, cloudDestinations: 1, warning: '' });
    render(<BackupsPage />);
    expect(await screen.findByText(/Without the recovery key/)).toBeInTheDocument();
    expect(api.getRecoveryKey).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain('ABCDE');
    fireEvent.click(screen.getByRole('button', { name: /Show recovery key/ }));
    expect(await screen.findByTestId('recovery-key')).toHaveTextContent('ABCDE-FGHIJ-KLMNO');
    fireEvent.click(screen.getByRole('button', { name: 'Hide' }));
    expect(document.body.textContent).not.toContain('ABCDE');
  });
});

describe('DestinationDialog', () => {
  it('shows the storage’s answer when the test fails and stores nothing', async () => {
    api.saveDestination.mockRejectedValue(Object.assign(new Error('x'), { name: 'ClientResponseError' }));
    const failing = vi.spyOn(useBackupsStore.getState(), 'saveDestination').mockResolvedValue('The storage refused the access key.');
    const close = vi.fn();
    render(<DestinationDialog onClose={close} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Object storage' }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Cloud' } });
    fireEvent.change(screen.getByLabelText('Endpoint'), { target: { value: 'https://s3.example' } });
    fireEvent.change(screen.getByLabelText('Bucket'), { target: { value: 'b' } });
    fireEvent.change(screen.getByLabelText('Access key'), { target: { value: 'AK' } });
    fireEvent.change(screen.getByLabelText('Secret key'), { target: { value: 'SK' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('The storage refused the access key.');
    expect(close).not.toHaveBeenCalled();
    expect(failing).toHaveBeenCalledWith(expect.objectContaining({ kind: 's3', credentials: { accessKey: 'AK', secretKey: 'SK' } }), undefined);
    failing.mockRestore();
  });

  it('offers only the backup disks under USB disk (not an internal data disk) and Add waits until the form is valid', async () => {
    const disk = (serial: string, name: string, role: 'backup' | 'data') => ({ serial, name, role, use: [], bytes: 4e12, free: 3e12, attached: true, mounted: true, parts: [], ifLost: '' });
    api.listBackupDisks.mockResolvedValue([{ serial: 'B1', label: 'Backup disk', model: 'WD', mount: '/mnt/b', sizeBytes: 1, freeBytes: 1 }]);
    useStorageMapStore.setState({ map: { disks: [disk('D1', 'Data disk', 'data'), disk('B1', 'Backup disk', 'backup')], summary: { sentence: '', worst: 'covered' } } });
    const save = vi.spyOn(useBackupsStore.getState(), 'saveDestination').mockResolvedValue(null);
    const close = vi.fn();
    render(<DestinationDialog onClose={close} />);
    expect(screen.getByRole('heading', { name: 'Add a destination' })).toBeInTheDocument();
    const radios = await within(await screen.findByRole('radiogroup', { name: 'Backup disk' })).findAllByRole('radio');
    expect(radios.map((r) => r.getAttribute('aria-label'))).toEqual(['Backup disk']);
    expect(screen.queryByRole('radio', { name: 'Data disk' })).toBeNull();
    const add = screen.getByRole('button', { name: 'Add' });
    expect(add).toBeDisabled();
    fireEvent.click(radios[0] as HTMLElement);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'My USB' } });
    expect(add).toBeEnabled();
    fireEvent.click(add);
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ kind: 'usb', config: expect.objectContaining({ diskSerial: 'B1', diskLabel: 'Backup disk' }) }), undefined);
    save.mockRestore();
    useStorageMapStore.setState({ map: null });
  });

  it('says in the Check step that off-site kinds need the recovery key', () => {
    render(<DestinationDialog onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Object storage' }));
    expect(screen.getByText(/recovery key is needed to read them/)).toBeInTheDocument();
  });

  it('titles a change with the name and keeps the kind fixed', () => {
    render(<DestinationDialog destination={cloud} onClose={vi.fn()} />);
    expect(screen.getByRole('heading', { name: 'Change Hetzner' })).toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: 'Kind of destination' })).toBeNull();
  });

  it('never prints a saved secret and says an empty field keeps it', () => {
    render(<DestinationDialog destination={cloud} onClose={vi.fn()} />);
    expect(screen.getAllByText(/Leave empty to keep it/).length).toBeGreaterThan(0);
    expect(screen.getByLabelText('Secret key')).toHaveValue('');
  });
});

describe('RestorePanel', () => {
  const point = { id: 's1', shortId: 's1', time: '2026-10-29T03:00:00Z', hostname: 'yard', paths: [], tags: [], bytes: 4_100_000_000, added: 0, source: 'app:immich', job: 'b1', preUpdate: false };

  async function open() {
    api.listRestorePoints.mockResolvedValue([point]);
    api.browseRestorePoint.mockResolvedValue([{ name: 'family', type: 'dir', path: '/mnt/data/family', size: 0, mtime: '' }, { name: 'a.jpg', type: 'file', path: '/mnt/data/a.jpg', size: 2048, mtime: '' }]);
    api.restoreApp.mockResolvedValue({ jobId: 'j9' });
    api.restoreFiles.mockResolvedValue({ jobId: 'j9' });
    render(<RestorePanel job={job()} destinations={[usb, cloud]} appNames={{ immich: 'Immich' }} />);
    // The folders come first in "What to restore"; these tests are about an app.
    expect(await screen.findByRole('combobox', { name: 'What to restore' })).toHaveValue('folder:/mnt/data/family');
    fireEvent.change(screen.getByRole('combobox', { name: 'What to restore' }), { target: { value: 'app:immich' } });
    await screen.findByRole('radio', { name: /Everything/ });
  }

  async function someFiles() {
    await open();
    fireEvent.click(screen.getByRole('radio', { name: /Some files/ }));
    await screen.findByLabelText('Choose a.jpg');
  }

  it('lists restore points of the chosen source at a reachable destination', async () => {
    await open();
    expect(api.listRestorePoints).toHaveBeenCalledWith('d2', 'app:immich');
    expect(within(await screen.findByRole('radiogroup', { name: 'Restore point' })).getByRole('radio')).toBeChecked();
    expect(api.browseRestorePoint).toHaveBeenCalledWith('d2', 's1', undefined);
  });

  it('restores an app only after its slug is typed', async () => {
    await open();
    fireEvent.click(screen.getByRole('radio', { name: /Where it was/ }));
    const go = screen.getByRole('button', { name: 'Restore Immich' });
    expect(go).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type immich to confirm'), { target: { value: 'immich' } });
    expect(go).toBeEnabled();
    fireEvent.click(go);
    await waitFor(() => expect(api.restoreApp).toHaveBeenCalledWith({ destination: 'd2', snapshot: 's1', app: 'immich', confirm: 'immich' }));
  });

  it('restores files in place only after `overwrite` is typed', async () => {
    await someFiles();
    expect(screen.getByRole('radio', { name: /Back in their place/ })).toBeDisabled();
    fireEvent.click(screen.getByLabelText('Choose a.jpg'));
    fireEvent.click(screen.getByRole('radio', { name: /Back in their place/ }));
    const go = screen.getByRole('button', { name: 'Replace files' });
    expect(go).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type overwrite to confirm'), { target: { value: 'overwrite' } });
    fireEvent.click(go);
    await waitFor(() => expect(api.restoreFiles).toHaveBeenCalledWith({ destination: 'd2', snapshot: 's1', paths: ['/mnt/data/a.jpg'], confirm: 'overwrite' }));
  });

  it('restores to another folder without replacing anything', async () => {
    await someFiles();
    fireEvent.click(screen.getByLabelText('Choose a.jpg'));
    fireEvent.click(screen.getByRole('radio', { name: /Another folder/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Somewhere else…' }));
    fireEvent.change(screen.getByLabelText('Folder on the box'), { target: { value: '/mnt/restored' } });
    fireEvent.change(screen.getByLabelText('New folder for the files'), { target: { value: 'Back' } });
    fireEvent.click(screen.getByRole('button', { name: 'Restore files' }));
    await waitFor(() => expect(api.restoreFiles).toHaveBeenCalledWith({ destination: 'd2', snapshot: 's1', paths: ['/mnt/data/a.jpg'], target: '/mnt/restored/Back' }));
  });

  it('browses into a folder', async () => {
    await someFiles();
    fireEvent.click(screen.getByRole('button', { name: 'family' }));
    await waitFor(() => expect(api.browseRestorePoint).toHaveBeenLastCalledWith('d2', 's1', '/mnt/data/family'));
  });
});

describe('Overview Backups card', () => {
  it('lists the failing backup first with its reason and links to /backups', async () => {
    api.getBackups.mockResolvedValue(overview({ jobs: [job({ id: 'ok', name: 'Settings', status: { running: false, nextRun: '', status: 'succeeded', destinations: [{ destination: 'd1', name: 'x', last: okRun, lastSuccess: okRun, waiting: false }] } }), job()] }));
    render(<BackupsCard />);
    const items = await screen.findAllByRole('listitem');
    expect(items[0]).toHaveTextContent('Photos off-site');
    expect(items[0]).toHaveTextContent('too many requests');
    expect(screen.getByRole('link', { name: 'Backups' })).toHaveAttribute('href', '/backups');
  });

  it('invites setting up backups when there is no destination', async () => {
    api.getBackups.mockResolvedValue(overview({ destinations: [], jobs: [] }));
    render(<BackupsCard />);
    expect(await screen.findByText('Nothing is backed up')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Set up backups' })).toHaveAttribute('href', '/backups');
    expect(document.querySelector('[data-empty-own]')).not.toBeNull();
  });
});

describe('live updates', () => {
  it('subscribes to the backups topic and reloads once for a burst of messages, without polling', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(<BackupsPage />);
      await screen.findByTestId('job-b1');
      const call = api.subscribeTopic.mock.calls.find((c) => (c as unknown[])[0] === 'backups') as unknown as [string, (e: unknown) => void];
      expect(call).toBeDefined();
      api.getBackups.mockClear();
      for (let i = 0; i < 3; i++) call[1]({ kind: 'run', id: `r${i}`, jobId: 'b1', status: 'running' });
      expect(api.getBackups).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(600);
      expect(api.getBackups).toHaveBeenCalledTimes(1);
      api.getBackups.mockClear();
      await vi.advanceTimersByTimeAsync(60_000);
      expect(api.getBackups).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('retry per destination', () => {
  it('retries only the destination that failed', async () => {
    api.runJob.mockResolvedValue({ jobId: 'j1' });
    render(<BackupsPage />);
    const row = await screen.findByTestId('job-b1');
    fireEvent.click(within(row).getByRole('button', { name: 'Retry Photos off-site for Hetzner only' }));
    await waitFor(() => expect(api.runJob).toHaveBeenCalledWith('b1', ['d2']));
  });

  it('offers no per-destination retry when every destination failed', async () => {
    const bothFailed = job();
    bothFailed.status.destinations = bothFailed.status.destinations.map((d) => ({ ...d, last: failedRun }));
    api.getBackups.mockResolvedValue(overview({ jobs: [bothFailed] }));
    render(<BackupsPage />);
    const row = await screen.findByTestId('job-b1');
    expect(within(row).queryByRole('button', { name: /only$/ })).toBeNull();
  });
});

describe('restore chart', () => {
  it('draws one bar per restore point, marks the chosen one and chooses on click', async () => {
    const mk = (id: string, day: number, added: number) => ({ id, shortId: id, time: `2026-10-${day}T03:00:00Z`, hostname: 'yard', paths: [], tags: [], bytes: 1, added, source: 'app:immich', job: 'b1', preUpdate: false });
    api.listRestorePoints.mockResolvedValue([mk('s3', 29, 3000), mk('s2', 28, 1000), mk('s1', 27, 500)]);
    api.browseRestorePoint.mockResolvedValue([]);
    render(<RestorePanel job={job()} destinations={[usb, cloud]} appNames={{ immich: 'Immich' }} />);
    const chart = await screen.findByTestId('restore-chart');
    const bars = within(chart).getAllByRole('button');
    expect(bars).toHaveLength(3);
    expect(bars[2]).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(bars[0] as HTMLElement);
    await waitFor(() => expect(api.browseRestorePoint).toHaveBeenLastCalledWith('d2', 's1', undefined));
    expect(within(chart).getAllByRole('button')[0]).toHaveAttribute('aria-pressed', 'true');
  });
});

describe('RestorePanel defaults and words', () => {
  it('names the chosen backup’s folder first, in words, and says when nothing has run yet', async () => {
    api.listRestorePoints.mockResolvedValue([]);
    const never = { ...job(), status: { ...job().status, status: 'never' as const } };
    render(<RestorePanel job={never} destinations={[usb, cloud]} appNames={{ immich: 'Immich' }} />);
    expect(await screen.findByRole('combobox', { name: 'What to restore' })).toHaveValue('folder:/mnt/data/family');
    expect(await screen.findByText(/The first backup runs tonight at/)).toBeInTheDocument();
  });

  it('shows an app’s path as the app’s name and a folder’s path as its own name', async () => {
    api.listRestorePoints.mockResolvedValue([{ id: 's1', shortId: 's1', time: '2026-10-29T03:00:00Z', hostname: 'yard', paths: [], tags: [], bytes: 1, added: 0, source: 'folder:/mnt/data/family', job: 'b1', preUpdate: false }]);
    api.browseRestorePoint.mockResolvedValue([{ name: '/srv/yard/apps/immich', type: 'dir', path: '/srv/yard/apps/immich', size: 0, mtime: '' }, { name: '/mnt/data1/Photos', type: 'dir', path: '/mnt/data1/Photos', size: 0, mtime: '' }]);
    render(<RestorePanel job={job()} destinations={[usb, cloud]} appNames={{ immich: 'Immich' }} />);
    expect(await screen.findByRole('button', { name: 'Immich and its data' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Photos' })).toBeInTheDocument();
  });
});
