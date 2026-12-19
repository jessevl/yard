/**
 * @file moveDialogs.test.tsx
 * @description The plan sheet and "Remove the old copy": Move is off while the plan is read, with problems or when a disk does not fit, and starts the planned move otherwise; the check box plans again; the problems are in plain words; the remove button stays off until the name matches, then asks for the confirmation token and removes with it.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MoveRequest } from '@/api';
import { move, plan } from '@/lib/moveFixtures';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useMovesStore } from '@/stores/movesStore';
import { MovePlanDialog } from './MovePlanDialog';
import { RemoveOldCopyDialog } from './RemoveOldCopyDialog';

const api = vi.hoisted(() => ({ planMove: vi.fn(), startMove: vi.fn(), confirmRemoveSource: vi.fn(), removeSource: vi.fn(), installRsync: vi.fn(), getJob: vi.fn(), getStorageMap: vi.fn(), listDisks: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const request: MoveRequest = { kind: 'app-files', app: 'lighthouse', sources: ['/srv/yard/apps/lighthouse/books'], destDisk: 'D1' };

beforeEach(() => {
  vi.clearAllMocks();
  useMovesStore.setState({ moves: null, error: null, actionError: null });
  useStorageMapStore.setState({ map: null, error: null });
  useDisksStore.setState({ list: null });
  api.getStorageMap.mockRejectedValue(new Error('no map'));
  api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: false, checkedAt: '' });
});

describe('the plan sheet', () => {
  it('shows the plan and starts the planned move', async () => {
    api.planMove.mockResolvedValue(move());
    api.startMove.mockResolvedValue(move({ state: 'queued' }));
    const onClose = vi.fn();
    const onStarted = vi.fn();
    render(<MovePlanDialog request={request} onClose={onClose} onStarted={onStarted} />);
    const button = screen.getByRole('button', { name: 'Move' });
    expect(button).toBeDisabled();
    expect(await screen.findByText("Move Lighthouse's files")).toBeInTheDocument();
    expect(screen.getByText('About 2 minutes')).toBeInTheDocument();
    expect(screen.getByText(/4,812/)).toBeInTheDocument();
    expect(screen.getByText('Lighthouse stops')).toBeInTheDocument();
    expect(screen.getByText("2.9 TB free", { selector: "dd" })).toBeInTheDocument();
    expect(screen.getByText('From system')).toBeInTheDocument();
    expect(screen.getByText('To data1')).toBeInTheDocument();
    expect(screen.getByText('While it moves')).toBeInTheDocument();
    expect(screen.getByText('The old copy stays on system until you remove it.')).toBeInTheDocument();
    expect(screen.getByLabelText('Check every file after copying')).toBeChecked();
    expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', options: expect.objectContaining({ verifyChecksum: true }) }));
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);
    await waitFor(() => expect(api.startMove).toHaveBeenCalledWith('k3j9x0a1b2c3d4e'));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(onStarted).toHaveBeenCalled();
    expect(useMovesStore.getState().moves?.[0]?.state).toBe('queued');
  });

  it('says that the folder holds the copy Yard kept and the plan can start', async () => {
    const message = '/srv/yard/apps/drift/data holds the copy Yard kept from the move on 8 November 2026. Yard brings it up to date and the app uses it again.';
    api.planMove.mockResolvedValue(move({ plan: plan({ reuses: [{ path: '/srv/yard/apps/drift/data', moveId: 'm1', date: '2026-11-08T10:00:00Z', message }] }) }));
    render(<MovePlanDialog request={request} onClose={vi.fn()} onStarted={vi.fn()} />);
    expect(await screen.findByText(message)).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move' })).toBeEnabled());
  });

  it('says an app has no files folder yet and that nothing is copied', async () => {
    const note = 'Lighthouse has no books yet. Yard makes the folder on data1 and points Lighthouse at it; nothing is copied.';
    api.planMove.mockResolvedValue(move({ plan: plan({ files: 0, bytes: 0, totalBytes: 0, notes: [note] }) }));
    render(<MovePlanDialog request={request} onClose={vi.fn()} onStarted={vi.fn()} />);
    expect(await screen.findByText(note)).toBeInTheDocument();
  });

  it('stays disabled and says why when the plan has problems', async () => {
    api.planMove.mockResolvedValue(move({ plan: plan({ ok: false, problems: ['data1 does not have the room: 12 GB needed, 4 GB free.'] }) }));
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    expect(await screen.findByText('data1 does not have the room: 12 GB needed, 4 GB free.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move' })).toBeDisabled();
  });

  it('stays disabled when a disk does not fit even if the plan lists no problem', async () => {
    const full = plan({ disks: plan().disks.map((d) => (d.role === 'destination' ? { ...d, fits: false } : d)) });
    api.planMove.mockResolvedValue(move({ plan: full }));
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    expect(await screen.findByText('data1 does not have the room.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move' })).toBeDisabled();
  });

  it('plans again when the check box changes and uses only the newest answer', async () => {
    api.planMove.mockResolvedValue(move());
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    const box = await screen.findByLabelText('Check every file after copying');
    fireEvent.click(box);
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(2));
    expect(api.planMove).toHaveBeenLastCalledWith(expect.objectContaining({ options: expect.objectContaining({ verifyChecksum: false }) }));
  });

  it('offers to install rsync when the host lacks it, then plans again', async () => {
    api.planMove
      .mockResolvedValueOnce(move({ plan: plan({ ok: false, rsyncMissing: true, problems: ['rsync is not installed on this server, and a move needs it. Install rsync, then plan the move again.'] }) }))
      .mockResolvedValueOnce(move());
    api.installRsync.mockResolvedValue({ jobId: 'j9' });
    const done = { id: 'j9', status: 'succeeded' } as never;
    api.getJob.mockResolvedValue(done);
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    expect(await screen.findByText(/rsync is not installed on this server/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move' })).toBeDisabled();
    useJobsStore.setState({ jobs: { j9: done } });
    fireEvent.click(screen.getByRole('button', { name: 'Install rsync' }));
    await waitFor(() => expect(api.installRsync).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Move' })).toBeEnabled());
    expect(screen.queryByRole('button', { name: 'Install rsync' })).not.toBeInTheDocument();
  });

  it('says in words when Yard could not plan', async () => {
    api.planMove.mockRejectedValue(new Error('x'));
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    expect(await screen.findByText('Yard could not plan this move.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Move' })).toBeDisabled();
  });

  it('is a Copy for a copy in', async () => {
    api.planMove.mockResolvedValue(move({ kind: 'copy-in', sources: ['/mnt/usb/Photos'] }));
    render(<MovePlanDialog request={{ kind: 'copy-in', sources: ['/mnt/usb/Photos'], destDisk: 'D1', destPath: 'Photos' }} onClose={() => undefined} />);
    expect(await screen.findByRole('button', { name: 'Copy' })).toBeInTheDocument();
    expect(screen.getByText('The files you copy from are not changed.')).toBeInTheDocument();
  });
});

describe('the To step', () => {
  const disk = (serial: string, name: string, role: string, use: string[], extra: object = {}) => ({ serial, name, role, use, bytes: 8e12, free: 4e12, attached: true, mounted: true, ifLost: '', parts: [], ...extra });
  const map = { disks: [disk('SYS', 'system', 'system', ['apps', 'files'], { bytes: 5e11, free: 3e11 }), disk('D1', 'data1', 'data', ['files']), disk('D2', 'data2', 'data', ['files']), disk('B1', 'backup-usb', 'backup', ['backup'])], summary: { sentence: '', worst: 'covered' } };

  it('lists the disks it can go to, the others dimmed with the reason, and plans again for another choice', async () => {
    api.getStorageMap.mockResolvedValue(map);
    api.planMove.mockResolvedValue(move());
    render(<MovePlanDialog request={request} onClose={() => undefined} />);
    const group = await screen.findByRole('radiogroup', { name: 'Move to which disk' });
    await waitFor(() => expect(within(group).getByRole('radio', { name: 'data2' })).toBeEnabled());
    expect(within(group).getByRole('radio', { name: 'data1' })).toBeChecked();
    expect(within(group).getByRole('radio', { name: 'system' })).toBeDisabled();
    expect(within(group).getByText('They are here now')).toBeInTheDocument();
    expect(within(group).getByRole('radio', { name: 'backup-usb' })).toBeDisabled();
    expect(within(group).getByText("Only for Yard's backups")).toBeInTheDocument();
    fireEvent.click(within(group).getByRole('radio', { name: 'data2' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledTimes(2));
    expect(api.planMove).toHaveBeenLastCalledWith(expect.objectContaining({ destDisk: 'D2' }));
  });

  it('says it is the app data in the title and offers Apps disks for it', async () => {
    api.getStorageMap.mockResolvedValue({ ...map, disks: [disk('SYS', 'system', 'system', ['apps']), disk('F1', 'fast', 'data', ['apps']), disk('D1', 'data1', 'data', ['files'])] });
    api.planMove.mockResolvedValue(move({ kind: 'app-state' }));
    render(<MovePlanDialog request={{ kind: 'app-state', app: 'lighthouse', destDisk: 'F1' }} onClose={() => undefined} />);
    expect(await screen.findByText("Move Lighthouse's app data")).toBeInTheDocument();
    const group = await screen.findByRole('radiogroup', { name: 'Move to which disk' });
    expect(within(group).getByRole('radio', { name: 'fast' })).toBeEnabled();
    expect(within(group).getByRole('radio', { name: 'data1' })).toBeDisabled();
    expect(within(group).getByText('Not set up for app data')).toBeInTheDocument();
  });
});

describe('Remove the old copy', () => {
  const done = move({ state: 'done', phase: 'done', report: { verified: true, copiedFiles: 4812, sourceRemoved: false } as never });

  it('stays off until the name matches, then asks for the token and removes with it', async () => {
    api.confirmRemoveSource.mockResolvedValue({ token: 'tok', expires: '' });
    api.removeSource.mockResolvedValue(move({ state: 'done', report: { verified: true, removing: true } as never }));
    const onClose = vi.fn();
    render(<RemoveOldCopyDialog move={done} onClose={onClose} />);
    expect(screen.getByText(/all 4,812 files were checked/)).toBeInTheDocument();
    const button = screen.getByRole('button', { name: 'Remove 12 GB' });
    expect(button).toBeDisabled();
    const field = screen.getByLabelText('Type books to confirm');
    fireEvent.change(field, { target: { value: 'Books' } });
    expect(button).toBeDisabled();
    fireEvent.change(field, { target: { value: 'books' } });
    expect(button).toBeEnabled();
    expect(api.confirmRemoveSource).not.toHaveBeenCalled();
    fireEvent.click(button);
    await waitFor(() => expect(api.removeSource).toHaveBeenCalledWith(done.id, 'tok'));
    expect(api.confirmRemoveSource).toHaveBeenCalledWith(done.id, 'books');
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it('shows the server’s refusal and removes nothing', async () => {
    api.confirmRemoveSource.mockRejectedValue(Object.assign(new Error('x'), { status: 400, response: { message: 'That is not the name.' } }));
    render(<RemoveOldCopyDialog move={done} onClose={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Type books to confirm'), { target: { value: 'books' } });
    fireEvent.click(screen.getByRole('button', { name: 'Remove 12 GB' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(api.removeSource).not.toHaveBeenCalled();
  });
});
