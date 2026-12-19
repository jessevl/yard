/**
 * @file panels.test.tsx
 * @description The Backups side panels and pages: a backup opens in a panel from its name, Pause saves the backup with `enabled` off, Delete asks for the backup's name and says the restore points stay, a destination opens in its own panel and is removed only after its name is typed, a destination whose backups were deleted outside Yard offers Start again, History lists the runs of every backup and opens one with its reason, and Restore offers a destination's contents without a backup naming them.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, BackupsOverview, Destination, RunView } from '@/api';
import { useBackupsStore } from '@/stores/backupsStore';
import { useRestoreStore } from '@/stores/restoreStore';
import { useStageStore } from '@frameer/shell/stageStore';
import { BackupsPage } from './BackupsPage';
import { DestinationsPage } from './DestinationsPage';
import { HistoryPage } from './HistoryPage';
import { RestorePage } from './RestorePage';

const api = vi.hoisted(() => ({
  getBackups: vi.fn(),
  getCoverage: vi.fn(),
  getDestinationHistory: vi.fn(),
  saveJob: vi.fn(),
  removeJob: vi.fn(),
  removeDestination: vi.fn(),
  startAgainDestination: vi.fn(),
  listRuns: vi.fn(),
  listRestorePoints: vi.fn(),
  browseRestorePoint: vi.fn(),
  listApps: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const failedRun: RunView = {
  id: 'r1', job: 'b1', destination: 'd2', status: 'failed', trigger: 'schedule', startedAt: '2026-10-29T01:42:00Z', finishedAt: '2026-10-29T01:43:00Z',
  changedBytes: 0, totalBytes: 0, duration: 60, restorePoints: 12, snapshots: [], error: 'Hetzner answered “too many requests”.', jobId: 'job-r1',
};
const okRun: RunView = { ...failedRun, id: 'r2', destination: 'd1', status: 'succeeded', error: '', changedBytes: 2_100_000_000, duration: 360, restorePoints: 41, jobId: 'job-r2', startedAt: '2026-10-29T03:00:00Z' };

const usb: Destination = { id: 'd1', name: 'backup-usb', kind: 'usb', config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: { bytes: 2_600_000_000_000, snapshots: 41, at: '' }, available: true, reason: '', jobs: 1, gone: false, address: '/mnt/usb/yard-backup' };
const cloud: Destination = { ...usb, id: 'd2', name: 'Hetzner', kind: 's3', hasCredentials: true, address: 'https://fsn1/bucket/yard' };

const photos: BackupJob = {
  id: 'b1', name: 'Photos off-site', enabled: true, system: false,
  sources: { apps: [{ slug: 'immich', consistency: 'auto' }], folders: [], settings: false },
  destinations: ['d1', 'd2'], schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
  status: { running: false, nextRun: '2026-10-30T02:00:00Z', status: 'failed', destinations: [{ destination: 'd2', name: 'Hetzner', last: failedRun, lastSuccess: null, waiting: false }, { destination: 'd1', name: 'backup-usb', last: okRun, lastSuccess: okRun, waiting: false }] },
};

const overview = (): BackupsOverview => ({ destinations: [usb, cloud], jobs: [photos], uncovered: 0, recoveryKey: { confirmedAt: null, cloudDestinations: 1, warning: '' }, pendingRestore: false });

/** The shell's side panel slot, so PanelContent has somewhere to render. */
function mountPanelSlot(): HTMLElement {
  const slot = document.createElement('div');
  slot.setAttribute('data-testid', 'slot');
  document.body.appendChild(slot);
  act(() => useStageStore.setState({ panelTarget: slot }));
  return slot;
}

let slot: HTMLElement;

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = '';
  api.getBackups.mockResolvedValue(overview());
  api.getCoverage.mockResolvedValue({ items: [], uncovered: 0 });
  api.listApps.mockResolvedValue({ apps: [{ slug: 'immich', name: 'Immich', managed: true }], system: [], counts: { all: 1 }, totals: { containers: 0 } });
  api.listRuns.mockResolvedValue([failedRun, okRun]);
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'backup.run', resource: '', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' });
  useBackupsStore.setState({ overview: null, coverage: null, disks: [], runs: {}, error: null });
  useRestoreStore.setState({ points: null, held: null, heldFor: '', files: null, dir: '', error: null });
  slot = mountPanelSlot();
});

describe('backup panel', () => {
  it('opens from the name and pauses the backup with enabled off', async () => {
    api.saveJob.mockResolvedValue(photos);
    render(<BackupsPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Photos off-site' }));
    const panel = await within(slot).findByTestId('job-panel');
    expect(panel).toHaveTextContent('Immich');
    expect(panel).toHaveTextContent('Every day 02:00');
    fireEvent.click(within(panel).getByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(api.saveJob).toHaveBeenCalledWith(expect.objectContaining({ name: 'Photos off-site', enabled: false }), 'b1'));
  });

  it('pauses from the row menu', async () => {
    api.saveJob.mockResolvedValue(photos);
    render(<BackupsPage />);
    await screen.findByTestId('job-b1');
    fireEvent.click(screen.getByRole('button', { name: 'Photos off-site actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Pause' }));
    await waitFor(() => expect(api.saveJob).toHaveBeenCalledWith(expect.objectContaining({ enabled: false }), 'b1'));
  });

  it('deletes only after the name is typed and says the restore points stay', async () => {
    api.removeJob.mockResolvedValue(undefined);
    render(<BackupsPage />);
    await screen.findByTestId('job-b1');
    fireEvent.click(screen.getByRole('button', { name: 'Photos off-site actions' }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete…' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('restore points already stored');
    const go = within(dialog).getByRole('button', { name: 'Delete backup' });
    expect(go).toBeDisabled();
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'Photos off-site' } });
    expect(go).toBeEnabled();
    fireEvent.click(go);
    await waitFor(() => expect(api.removeJob).toHaveBeenCalledWith('b1'));
  });
});

describe('destination panel', () => {
  it('opens from the card, lists the backups that write there and removes only after the name is typed', async () => {
    api.removeDestination.mockResolvedValue(undefined);
    render(<BackupsPage />);
    const card = await screen.findByRole('region', { name: 'backup-usb' });
    fireEvent.click(within(card).getByRole('button', { name: 'backup-usb' }));
    const panel = await within(slot).findByTestId('destination-panel');
    expect(panel).toHaveTextContent('Photos off-site');
    fireEvent.click(within(panel).getByRole('button', { name: 'Remove destination' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('stay where they are');
    fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'backup-usb' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove destination' }));
    await waitFor(() => expect(api.removeDestination).toHaveBeenCalledWith('d1'));
  });

  it('offers Start again on a destination whose backups were deleted outside Yard', async () => {
    api.getBackups.mockResolvedValue({ ...overview(), destinations: [usb, { ...cloud, gone: true }] });
    api.startAgainDestination.mockResolvedValue({ ...cloud, usage: null, gone: false });
    render(<BackupsPage />);
    const card = await screen.findByRole('region', { name: 'Hetzner' });
    expect(card).toHaveTextContent('Backups gone');
    expect(card).toHaveTextContent('deleted outside Yard');
    expect(within(card).queryByRole('button', { name: 'Fix Hetzner' })).toBeNull();
    fireEvent.click(within(card).getByRole('button', { name: 'Hetzner' }));
    const panel = await within(slot).findByTestId('destination-panel');
    expect(panel).toHaveTextContent('do not come back');
    fireEvent.click(within(panel).getByRole('button', { name: 'Start again at Hetzner' }));
    await waitFor(() => expect(api.startAgainDestination).toHaveBeenCalledWith('d2'));
    await waitFor(() => expect(within(card).queryByText('Backups gone')).toBeNull());
    expect(within(card).queryByRole('button', { name: 'Start again at Hetzner' })).toBeNull();
  });

  it('shows why Start again was refused', async () => {
    api.getBackups.mockResolvedValue({ ...overview(), destinations: [usb, { ...cloud, gone: true }] });
    api.startAgainDestination.mockRejectedValue(Object.assign(new Error('x'), { status: 400, response: { message: 'The backups at Hetzner are still there. Yard goes on using them.' } }));
    render(<BackupsPage />);
    const card = await screen.findByRole('region', { name: 'Hetzner' });
    fireEvent.click(within(card).getByRole('button', { name: 'Start again at Hetzner' }));
    expect(await within(card).findByRole('alert')).toHaveTextContent(/still there|could not start/);
  });

  it('opens from a row of the Destinations page', async () => {
    render(<DestinationsPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Hetzner' }));
    expect(await within(slot).findByTestId('destination-panel')).toHaveTextContent('https://fsn1/bucket/yard');
  });

  it('says so when there are fewer than two size points, and draws the size over time from two', async () => {
    api.getDestinationHistory.mockResolvedValueOnce({ range: '30d', points: [[1000, 5e9]] });
    render(<DestinationsPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Hetzner' }));
    const panel = await within(slot).findByTestId('destination-panel');
    await waitFor(() => expect(api.getDestinationHistory).toHaveBeenCalledWith('d2', '30d'));
    expect(panel).toHaveTextContent('The size over time appears after a few backups.');
    expect(within(panel).queryByRole('img', { name: /stored size/ })).toBeNull();
  });

  it('draws the stored size when the history has points', async () => {
    api.getDestinationHistory.mockResolvedValue({ range: '30d', points: [[1000, 5e9], [90000, 6e9]] });
    render(<DestinationsPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Hetzner' }));
    const panel = await within(slot).findByTestId('destination-panel');
    expect(await within(panel).findByRole('img', { name: /Hetzner stored size/ })).toBeTruthy();
  });
});

describe('History', () => {
  it('lists the runs of every backup, newest first, and opens one with its reason', async () => {
    render(<HistoryPage />);
    const failed = await screen.findByTestId('run-r1');
    expect(screen.getByTestId('run-r2').compareDocumentPosition(failed) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(api.listRuns).toHaveBeenCalledWith('b1');
    fireEvent.click(within(failed).getAllByRole('button')[0] as HTMLElement);
    expect(await within(slot).findByTestId('run-panel')).toHaveTextContent('too many requests');
  });
});

describe('Restore', () => {
  it('restores straight from a destination, offering what its restore points hold', async () => {
    const point = { id: 's1', shortId: 's1', time: '2026-10-29T03:00:00Z', hostname: 'yard', paths: [], tags: [], bytes: 1, added: 0, source: 'app:immich', job: 'gone', preUpdate: false };
    api.listRestorePoints.mockResolvedValue([point]);
    api.browseRestorePoint.mockResolvedValue([]);
    render(<RestorePage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Hetzner' }));
    expect(await within(slot).findByTestId('restore-panel')).toBeInTheDocument();
    expect(api.listRestorePoints).toHaveBeenCalledWith('d2');
    await waitFor(() => expect(api.listRestorePoints).toHaveBeenCalledWith('d2', 'app:immich'));
    expect(within(slot).getByRole('combobox', { name: 'What to restore' })).toHaveTextContent('Immich');
  });
});
