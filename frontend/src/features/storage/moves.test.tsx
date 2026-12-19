/**
 * @file moves.test.tsx
 * @description Moves on Storage: a running move is one row of the source and destination disks' parts lists ("Moving in: ... from system", a meter and its percentage) that opens the move panel; the Moves page lists moves as rows with a state word and progress; the panel's Pause, Resume and Cancel call the API, a failed check lists its files with "Copy these again", and a done move offers "Remove the old copy"; the part panel's Move asks for a Files disk other than the current one.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, MapDisk } from '@/api';
import { move } from '@/lib/moveFixtures';
import { useDisksStore } from '@/stores/disksStore';
import { useMovesStore } from '@/stores/movesStore';
import { DiskCard } from './DiskCard';
import { MovePanel } from './MovePanel';
import { MovesPage } from './MovesPage';
import { PartPanel } from './PartPanel';

const api = vi.hoisted(() => ({
  listMoves: vi.fn(),
  pauseMove: vi.fn(),
  resumeMove: vi.fn(),
  cancelMove: vi.fn(),
  planMove: vi.fn(),
  getApp: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function disk(patch: Partial<Disk>): Disk {
  return {
    id: 'd', serial: 'D1', name: 'data1', model: 'WD Red Plus', path: '/dev/sdb', kind: 'HDD', size: 8e12, role: 'data', use: ['files'], suggestedUse: [], useHint: '', mount: '/mnt/data1', fs: 'ext4', uuid: '',
    attached: true, mounted: true, new: false, hasData: true, ejected: false, managed: true, usage: { used: 5e12, size: 8e12 }, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: false,
    temperature: null, powerOnHours: 0, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

const mapData: MapDisk = {
  serial: 'D1', name: 'data1', role: 'data', use: ['files'], bytes: 8e12, free: 3e12, attached: true, mounted: true, ifLost: 'Nothing is lost.',
  parts: [{ kind: 'folder', ref: 'f1', label: 'Family share', apps: [], path: '/mnt/data1/family', bytes: 1e12, backup: { state: 'covered', jobs: [], last: null } }],
};

const running = move({ state: 'running', phase: 'copy', progress: { bytes: 1, rate: 1, percent: 42, files: 1, etaSeconds: 600, updatedAt: '' } });

beforeEach(() => {
  vi.clearAllMocks();
  useMovesStore.setState({ moves: null, error: null, actionError: null });
  useDisksStore.setState({ list: null, error: null, actionError: null, useErrors: {}, useNotes: {} });
});

describe('the moving row of a disk card', () => {
  it('shows "Moving in" on the destination, with the percentage, and opens the move', () => {
    const onSelectPart = vi.fn();
    render(<DiskCard disk={disk({})} selected={false} onSelect={() => undefined} map={mapData} selectedPart={null} onSelectPart={onSelectPart} moves={[running]} />);
    const row = screen.getByTestId(`moving-${running.id}`);
    expect(within(row).getByText('Moving in: Lighthouse files from system')).toBeInTheDocument();
    expect(within(row).getByText('42%')).toBeInTheDocument();
    expect(within(row).getByRole('meter')).toHaveAttribute('aria-valuenow', '42');
    fireEvent.click(row);
    expect(onSelectPart).toHaveBeenCalledWith(`move~${running.id}`);
  });

  it('shows "Moving out" on the source, and a waiting move as a word instead of a percentage', () => {
    render(<DiskCard disk={disk({ serial: 'SYS', name: 'system' })} selected={false} onSelect={() => undefined} map={{ ...mapData, serial: 'SYS', name: 'system' }} selectedPart={null} onSelectPart={() => undefined} moves={[move({ state: 'queued' })]} />);
    const row = screen.getByTestId(`moving-${running.id}`);
    expect(within(row).getByText('Moving out: Lighthouse files to data1')).toBeInTheDocument();
    expect(within(row).getByText('Waiting for the disk')).toBeInTheDocument();
    expect(within(row).queryByText(/%/)).toBeNull();
  });
});

describe('the Moves page and the move panel', () => {
  it('lists a move as a row with its state, progress and time left', async () => {
    api.listMoves.mockResolvedValue([running, move({ id: 'z', state: 'done', phase: 'done', report: { verified: true } as never })]);
    render(<MovesPage />);
    const table = await screen.findByTestId('moves-table');
    expect(within(table).getByText('Copying')).toBeInTheDocument();
    expect(within(table).getByText('42% · 10 min left')).toBeInTheDocument();
    expect(within(table).getByText('Done')).toBeInTheDocument();
    expect(within(table).getByRole('button', { name: 'Report' })).toBeInTheDocument();
    expect(within(table).getAllByText('system → data1').length).toBe(2);
  });

  it('pauses, resumes and cancels through the API', async () => {
    api.pauseMove.mockResolvedValue({ ...running, state: 'paused' });
    api.resumeMove.mockResolvedValue(running);
    api.cancelMove.mockResolvedValue({ ...running, state: 'cancelled' });
    render(<MovePanel move={running} />);
    fireEvent.click(screen.getByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(api.pauseMove).toHaveBeenCalledWith(running.id));
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(api.cancelMove).toHaveBeenCalledWith(running.id));
  });

  it('offers Resume for a paused move', async () => {
    api.resumeMove.mockResolvedValue(running);
    render(<MovePanel move={{ ...running, state: 'paused' }} />);
    expect(screen.queryByRole('button', { name: 'Pause' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    await waitFor(() => expect(api.resumeMove).toHaveBeenCalledWith(running.id));
  });

  it('lists the files a failed check found, and "Copy these again" resumes', async () => {
    api.resumeMove.mockResolvedValue(running);
    const failed = move({ state: 'failed', phase: 'verify', report: { differenceCount: 2, differences: [{ path: 'books/a.epub', flags: '>fcst', kind: 'content' }, { path: 'books/b.epub', flags: '>f+++', kind: 'missing' }], verified: false, warnings: [] } as never });
    render(<MovePanel move={failed} />);
    const list = screen.getByRole('list', { name: 'Files that differ' });
    expect(within(list).getByText('books/a.epub')).toBeInTheDocument();
    expect(within(list).getByText('missing')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Copy these again' }));
    await waitFor(() => expect(api.resumeMove).toHaveBeenCalledWith(failed.id));
  });

  it('lists the steps of an app move with where it is, and offers removing the old copy when done', () => {
    const { unmount } = render(<MovePanel move={move({ state: 'running', phase: 'last-pass' })} />);
    const steps = screen.getByRole('list', { name: 'Steps' });
    expect(within(steps).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'CopyDone', 'Copy againDone', 'Stop the appDone', 'Last passNow', 'CheckWaiting', 'SwitchWaiting', 'Start the appWaiting', 'DoneWaiting',
    ]);
    unmount();
    render(<MovePanel move={move({ state: 'done', phase: 'done', report: { verified: true, verifyMode: 'checksum', copiedFiles: 4812, copiedBytes: 12e9, seconds: 120, averageRate: 1e8, differences: [], differenceCount: 0, warnings: [], sourceRemoved: false } as never })} />);
    expect(screen.getByText('every file, by its contents')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove the old copy…' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove the old copy…' }));
    expect(screen.getByRole('button', { name: 'Remove 12 GB' })).toBeDisabled();
  });

  it('offers no removal when nothing was left behind and says so', () => {
    render(<MovePanel move={move({ state: 'done', phase: 'done', report: { verified: true, verifyMode: 'checksum', copiedFiles: 0, copiedBytes: 0, seconds: 20, averageRate: 0, differences: [], differenceCount: 0, warnings: [], sourceRemoved: false, noOldCopy: true } as never })} />);
    expect(screen.queryByRole('button', { name: 'Remove the old copy…' })).toBeNull();
    expect(screen.getByText('Nothing was left behind.')).toBeInTheDocument();
  });

  it('hides removing a copy that is in use again and says since when', () => {
    render(<MovePanel move={move({ state: 'done', phase: 'done', report: { verified: true, verifyMode: 'checksum', copiedFiles: 4812, copiedBytes: 12e9, seconds: 120, averageRate: 1e8, differences: [], differenceCount: 0, warnings: [], sourceRemoved: false, sourceReused: true, reusedBy: 'x', reusedAt: '2026-11-09T12:00:00Z' } as never })} />);
    expect(screen.queryByRole('button', { name: 'Remove the old copy…' })).toBeNull();
    expect(screen.getByText('Its old copy is in use again since 9 Nov 2026.')).toBeInTheDocument();
  });
});

describe('Move on a part', () => {
  it('asks for a Files disk other than the current one with its free space, then plans', async () => {
    useDisksStore.setState({ list: { disks: [disk({}), disk({ id: 'e', serial: 'D2', name: 'data2', usage: { used: 1e12, size: 4e12 } })], summary: { used: 0, size: 0, disks: 2, new: 0 }, smartMissing: false, checkedAt: '' } });
    api.planMove.mockResolvedValue(move({ kind: 'folder', sources: ['/mnt/data1/family'], destDisk: 'D2' }));
    render(<PartPanel part={mapData.parts[0] as never} disk={mapData} />);
    fireEvent.click(screen.getByRole('button', { name: 'Move' }));
    const select = screen.getByLabelText('Where to');
    const options = within(select).getAllByRole('option').map((o) => o.textContent);
    expect(options).toEqual(['Choose…', 'data2 · 3 TB free']);
    expect(screen.getByRole('button', { name: 'Plan the move' })).toBeDisabled();
    fireEvent.change(select, { target: { value: 'disk:D2' } });
    fireEvent.click(screen.getByRole('button', { name: 'Plan the move' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'folder', folder: 'f1', destDisk: 'D2' })));
  });

  it('plans the bind row’s own folder as the files to move for an app that is not a suite app (Yard cannot tell without a label)', async () => {
    useDisksStore.setState({ list: { disks: [disk({ serial: 'SYS', name: 'system', role: 'system', use: ['apps'], mount: '/' }), disk({})], summary: { used: 0, size: 0, disks: 2, new: 0 }, smartMissing: false, checkedAt: '' } });
    api.planMove.mockResolvedValue(move());
    const sysMap: MapDisk = { ...mapData, serial: 'SYS', name: 'system', use: ['apps'], parts: [] };
    render(<PartPanel part={{ kind: 'app', ref: 'wiki', label: 'Wiki', apps: ['Wiki'], path: '/srv/yard/apps/wiki/books', bytes: 1, backup: { state: 'none', jobs: [], last: null } }} disk={sysMap} />);
    fireEvent.click(screen.getByRole('button', { name: 'Move' }));
    fireEvent.change(screen.getByLabelText('Where to'), { target: { value: 'disk:D1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Plan the move' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'wiki', destDisk: 'D1', sources: ['/srv/yard/apps/wiki/books'] })));
  });

  it('offers no Move on a suite app’s data folder: it holds the database, files and state have their own moves', () => {
    const sysMap: MapDisk = { ...mapData, serial: 'SYS', name: 'system', use: ['apps'], parts: [] };
    render(<PartPanel part={{ kind: 'app', ref: 'drift', label: 'Drift', apps: ['Drift'], path: '/srv/yard/apps/drift/data', bytes: 1, backup: { state: 'none', jobs: [], last: null } }} disk={sysMap} />);
    expect(screen.queryByRole('button', { name: 'Move' })).toBeNull();
  });
});
