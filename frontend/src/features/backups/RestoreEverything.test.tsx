/**
 * @file RestoreEverything.test.tsx
 * @description The restore panel's settings and everything choices against a mocked API: settings show no file list and send `restore settings`; Everything lists the parts of the newest run ticked, leaves an unticked part out of the request and needs `restore everything`.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, Destination, RunView } from '@/api';
import { useRestoreStore } from '@/stores/restoreStore';
import { RestorePanel } from './RestorePanel';

const api = vi.hoisted(() => ({
  listRestorePoints: vi.fn(),
  browseRestorePoint: vi.fn(),
  listRuns: vi.fn(),
  restoreSettings: vi.fn(),
  restoreEverything: vi.fn(),
  recoverRestart: vi.fn(),
  getJob: vi.fn(),
  getHealth: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const disk: Destination = { id: 'd1', name: 'backup-usb', kind: 'usb', config: {}, hasCredentials: false, ownPassword: false, initialisedAt: '', lastCheck: null, usage: { bytes: 1, snapshots: 1, at: '' }, available: true, reason: '', jobs: 1, gone: false, address: '/mnt/usb' };
const job: BackupJob = {
  id: 'b1', name: 'Everything', enabled: true, system: false,
  sources: { apps: [{ slug: 'immich', consistency: 'auto' }], folders: ['/mnt/data/docs'], settings: true },
  destinations: ['d1'], schedule: { kind: 'daily', time: '02:00' }, retention: { daily: 7, weekly: 4, monthly: 12 }, dumpMode: 'auto',
  status: { running: false, nextRun: '', status: 'succeeded', destinations: [] },
};
const run = (id: string, startedAt: string, over: Partial<RunView> = {}): RunView => ({
  id, job: 'b1', destination: 'd1', status: 'succeeded', trigger: 'schedule', startedAt, finishedAt: startedAt, changedBytes: 1, totalBytes: 2, duration: 1, restorePoints: 3, error: '', jobId: 'x',
  snapshots: [{ source: 'settings', id: 's-set', added: 1, total: 1 }, { source: 'folder:/mnt/data/docs', id: 's-doc', added: 1, total: 1 }, { source: 'app:immich', id: 's-app', added: 1, total: 1 }],
  ...over,
});
const point = { id: 's-set', shortId: 's-set', time: '2026-10-29T03:00:00Z', hostname: 'yard', paths: [], tags: [], bytes: 10, added: 0, source: 'settings', job: 'b1', preUpdate: false };

beforeEach(() => {
  vi.clearAllMocks();
  useRestoreStore.setState({ points: null, files: null, dir: '', error: null });
  api.listRestorePoints.mockResolvedValue([point]);
  api.browseRestorePoint.mockResolvedValue([]);
  api.getJob.mockResolvedValue({ id: 'j9', kind: 'backup.restore', resource: '', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '' });
  api.listRuns.mockResolvedValue([
    run('old', '2026-10-28T02:00:00Z'),
    run('new', '2026-10-29T02:00:00Z'),
    run('failed', '2026-10-30T02:00:00Z', { status: 'failed' }),
    run('other-disk', '2026-10-31T02:00:00Z', { destination: 'd9' }),
  ]);
});

const panel = () => render(<RestorePanel job={job} destinations={[disk]} appNames={{ immich: 'Immich' }} />);

describe('RestorePanel settings and everything', () => {
  it('puts settings back without a file list, after `restore settings` is typed', async () => {
    api.restoreSettings.mockResolvedValue({ restartRequired: true, canRestart: true });
    panel();
    const select = await screen.findByRole('combobox', { name: 'What to restore' });
    await screen.findByRole('radiogroup', { name: 'Restore point' });
    api.browseRestorePoint.mockClear();
    fireEvent.change(select, { target: { value: 'settings' } });
    expect(await screen.findByText(/Yard’s settings as they were on/)).toBeInTheDocument();
    expect(screen.queryByRole('list', { name: 'Files in the restore point' })).not.toBeInTheDocument();
    expect(api.browseRestorePoint).not.toHaveBeenCalled();
    const go = screen.getByRole('button', { name: 'Put settings back' });
    expect(go).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type restore settings to confirm'), { target: { value: 'restore settings' } });
    fireEvent.click(go);
    await waitFor(() => expect(api.restoreSettings).toHaveBeenCalledWith({ destination: 'd1', snapshot: 's-set', confirm: 'restore settings' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Restart Yard now' }));
    await waitFor(() => expect(api.recoverRestart).toHaveBeenCalled());
    expect(await screen.findByText(/Yard is restarting/)).toBeInTheDocument();
  });

  it('lists the parts of the newest run ticked and leaves an unticked one out of the request', async () => {
    api.restoreEverything.mockResolvedValue({ jobId: 'j9', restartRequired: true });
    panel();
    fireEvent.change(await screen.findByRole('combobox', { name: 'What to restore' }), { target: { value: 'everything:' } });
    const immich = await screen.findByRole('checkbox', { name: 'Immich' });
    expect(immich).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Docs' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Yard’s own settings' })).toBeChecked();
    // Two usable days only: the failed run and the other destination's run are not offered.
    expect(screen.getAllByRole('radio', { name: /^\d|[A-Z][a-z]{2}/ })).toHaveLength(2);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Docs' }));
    const go = screen.getByRole('button', { name: 'Put everything back' });
    expect(go).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type restore everything to confirm'), { target: { value: 'restore everything' } });
    fireEvent.click(go);
    await waitFor(() => expect(api.restoreEverything).toHaveBeenCalledWith({ destination: 'd1', run: 'new', parts: ['app:immich', 'settings'], confirm: 'restore everything' }));
  });
});
