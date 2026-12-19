/**
 * @file release.test.tsx
 * @description The wizard's Disks step for a disk that was part of a storage set from another system: it starts as left alone, offers "Erase and use it" with the plain-words sentence beside the typed confirmation, offers neither keep nor backups (nothing on it can be kept), and a disk with something in the way cannot be erased. The disks client passes the release field through.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { createDisksClient, setDisksClient, type DiskCalls, type DisksClient, type SetupDisk } from '@/api';
import { DisksStep } from './DisksStep';

const base: SetupDisk = { id: 'S5Y1', name: 'Samsung SSD 870', model: 'Samsung SSD 870', sizeBytes: 8e12, hasData: true, fs: 'linux_raid_member', mountPoint: '', system: false, use: [], suggestedUse: [], freeBytes: 8e12 };
const synology: SetupDisk = { ...base, release: { arrays: ['md125', 'md127', 'md126'], groups: ['vg1'], groupBytes: 7.3e12, blocker: '' } };
const client = (disks: SetupDisk[]): DisksClient & { apply: ReturnType<typeof vi.fn> } => ({ list: vi.fn().mockResolvedValue(disks), apply: vi.fn().mockResolvedValue(undefined), setUse: vi.fn().mockResolvedValue(undefined) });

describe('DisksStep with a disk from another system', () => {
  it('starts as left alone, offers the erase with the plain sentence, and needs "erase" typed', async () => {
    const c = client([synology]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText(/Part of a storage set from another system \(3 RAID arrays, 1 LVM group with 7.3 TB\)/);
    expect(screen.getByLabelText('What to do')).toHaveValue('ignore');
    const options = screen.getAllByRole('option').map((o) => o.textContent);
    expect(options).toEqual(['Erase and use it', 'Leave alone']);
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'format' } });
    expect(screen.getByText('This disk was part of a storage set from another system (3 RAID arrays, 1 LVM group with 7.3 TB). Erasing removes them too.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(c.apply).toHaveBeenCalledWith('S5Y1', 'format', { fs: 'ext4', confirm: 'erase', use: ['apps', 'files'] }));
  });

  it('does not offer the erase while something stands in the way, and says why', async () => {
    const why = 'This disk holds an encrypted storage that is open (luks-5d6e). Close it first, then erase the disk.';
    setDisksClient(client([{ ...base, release: { arrays: [], groups: [], groupBytes: 0, blocker: why } }]));
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    expect(await screen.findByText(why)).toBeInTheDocument();
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Leave alone']);
  });

  it('passes the release field from the API through to the step', async () => {
    const detail = { release: { arrays: ['md0'], groups: [], groupBytes: 0, blocker: '' } };
    const calls = {
      listDisks: vi.fn().mockResolvedValue({ disks: [{ serial: 'S1', role: '', new: true, attached: true, model: 'X', name: '', size: 1, hasData: true, fs: '', mount: '', use: [], suggestedUse: [], partitions: [], ...detail }] }),
    } as unknown as DiskCalls;
    const list = await createDisksClient(calls).list();
    expect(list?.[0]?.release).toEqual(detail.release);
  });
});
