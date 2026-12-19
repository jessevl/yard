/**
 * @file FilesSplitOffer.test.tsx
 * @description The offer to move the files of an app whose files are still inside `./data`: its sentence names the disk the files are on (the system disk, or the Apps disk that /srv/yard/apps is bound from) and the Files disk with its size; it shows only with another Files disk ready and no open move of the app; its button plans an app-files move to that disk.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, Move, Placement } from '@/api';
import { splitOffer } from '@/lib/prebuiltText';
import { FilesSplitOffer } from './FilesSplitOffer';

const api = vi.hoisted(() => ({ planMove: vi.fn(), listPrebuilt: vi.fn(), listDisks: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const disk = (serial: string, name: string, role: 'system' | 'data', use: string[], size = 8e12): Disk => ({ serial, name, role, use, size, attached: true, mounted: true, ejected: false }) as unknown as Disk;
const system = disk('S1', 'system', 'system', ['apps']);
const data1 = disk('S2', 'data1', 'data', ['files'], 8e12);
const placement: Placement = { state: { serial: 'S1', name: 'system' }, files: null, filesInState: true };
const move = (state: Move['state'], app = 'drift'): Move => ({ id: `m-${state}-${app}`, app, state }) as unknown as Move;

beforeEach(() => {
  vi.clearAllMocks();
  api.listPrebuilt.mockResolvedValue([]);
  api.listDisks.mockResolvedValue({ disks: [] });
});

describe('splitOffer', () => {
  it('names the system disk and the Files disk with its size', () => {
    expect(splitOffer('drift', placement, [system, data1], [])?.sentence).toBe('Files are on the system disk. Move them to data1 (8 TB)?');
  });

  it('names the Apps disk when ./data is on a bound Apps disk, and offers the other Files disk', () => {
    const fast = disk('S3', 'fast', 'data', ['apps'], 5e11);
    const bound: Placement = { state: { serial: 'S3', name: 'fast' }, files: null, filesInState: true };
    expect(splitOffer('drift', bound, [system, fast, data1], [])?.sentence).toBe('Files are on fast. Move them to data1 (8 TB)?');
  });

  it('offers nothing without the flag, without another Files disk, while moves load, or while a move of the app is open', () => {
    expect(splitOffer('drift', { ...placement, filesInState: false }, [system, data1], [])).toBeNull();
    expect(splitOffer('drift', placement, [system], [])).toBeNull();
    // The disk holding ./data is not another disk.
    const both = disk('S1', 'system', 'data', ['apps', 'files']);
    expect(splitOffer('drift', placement, [both], [])).toBeNull();
    expect(splitOffer('drift', placement, [system, data1], null)).toBeNull();
    for (const state of ['queued', 'running', 'paused', 'verifying', 'switching'] as const) {
      expect(splitOffer('drift', placement, [system, data1], [move(state)])).toBeNull();
    }
    // A finished move, or another app's move, does not hide it.
    expect(splitOffer('drift', placement, [system, data1], [move('failed'), move('running', 'harbour')])).not.toBeNull();
  });
});

describe('FilesSplitOffer', () => {
  it('asks and opens the plan sheet for the app’s files on the Files disk', async () => {
    api.planMove.mockResolvedValue({ id: 'p1', kind: 'app-files', sources: [], destination: '', sourceDisk: 'S1', destDisk: 'S2', app: 'drift', plan: null, state: 'planned' });
    render(<FilesSplitOffer slug="drift" name="Drift" placement={placement} disks={[system, data1]} moves={[]} />);
    expect(screen.getByTestId('files-split-drift')).toHaveTextContent('Files are on the system disk. Move them to data1 (8 TB)?');
    fireEvent.click(screen.getByRole('button', { name: 'Move the files of Drift to data1' }));
    await waitFor(() => expect(api.planMove).toHaveBeenCalledWith(expect.objectContaining({ kind: 'app-files', app: 'drift', destDisk: 'S2' })));
    expect(api.planMove.mock.calls[0]?.[0]).not.toHaveProperty('sources');
  });

  it('shows nothing while a move of the app runs', () => {
    render(<FilesSplitOffer slug="drift" name="Drift" placement={placement} disks={[system, data1]} moves={[move('running')]} />);
    expect(screen.queryByTestId('files-split-drift')).toBeNull();
  });

  it('reads the catalogue again when a move of the app changes state', async () => {
    const { rerender } = render(<FilesSplitOffer slug="drift" name="Drift" placement={placement} disks={[system, data1]} moves={[move('running')]} />);
    expect(api.listPrebuilt).not.toHaveBeenCalled();
    rerender(<FilesSplitOffer slug="drift" name="Drift" placement={placement} disks={[system, data1]} moves={[{ ...move('running'), state: 'done' } as Move]} />);
    await waitFor(() => expect(api.listPrebuilt).toHaveBeenCalledTimes(1));
  });
});
