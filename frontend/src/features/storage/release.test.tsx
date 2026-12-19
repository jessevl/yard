/**
 * @file release.test.tsx
 * @description The Storage screens for a disk that was part of a storage set from another system: the new-disk banner says so and offers the setup, the erase confirmation lists what is on the disk in plain words and still needs "erase" typed, and a disk with something in the way cannot be formatted and says why.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { DisksPage } from './DisksPage';
import { SetupDialog } from './SetupDialog';

const api = vi.hoisted(() => ({
  listDisks: vi.fn(),
  refreshDisks: vi.fn(),
  getDisk: vi.fn(),
  requestEraseToken: vi.fn(),
  setupDisk: vi.fn(),
  ignoreDisk: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function disk(patch: Partial<Disk> = {}): Disk {
  return {
    id: '', serial: 'S5Y1', name: '', model: 'Samsung SSD 870', path: '/dev/sdb', kind: 'SSD', size: 8e12, role: '', use: [], suggestedUse: [], useHint: '', mount: '', fs: 'linux_raid_member', uuid: '', attached: true, mounted: false, new: true,
    hasData: true, ejected: false, managed: false, usage: null, partitions: [{ path: '/dev/sdb3', fs: 'linux_raid_member', label: '', size: 8e12, mountpoints: [], usable: false }], lastSeen: null, job: '', health: 'unknown', findings: [], smartSupported: false, temperature: null,
    powerOnHours: 0, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

const synology = disk({ release: { arrays: ['md125', 'md127', 'md126'], groups: ['vg1'], groupBytes: 7.3e12, blocker: '' } });
const sentence = 'This disk was part of a storage set from another system (3 RAID arrays, 1 LVM group with 7.3 TB). Erasing removes them too.';

beforeEach(() => {
  vi.clearAllMocks();
  api.requestEraseToken.mockResolvedValue({ token: 'tok', expiresAt: '' });
  api.setupDisk.mockResolvedValue({ jobId: 'j1' });
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'disk.setup', resource: 'disk:S5Y1', status: 'running', progress: 3, message: 'Releasing the storage set that was on the disk', actor: '', error: '', created: '', started: '', finished: '' });
  api.listDisks.mockResolvedValue({ disks: [synology], summary: { used: 0, size: 0, disks: 1, new: 1 }, smartMissing: false, checkedAt: '' });
  useDisksStore.setState({ list: null, error: null, actionError: null });
});

describe('SetupDialog on a disk from another system', () => {
  it('lists what is on the disk in the erase confirmation and still needs "erase" typed', async () => {
    render(<SetupDialog disk={synology} all={[synology]} onClose={() => undefined} />);
    expect(screen.getByRole('alert')).toHaveTextContent(sentence);
    expect(screen.getByRole('alert').textContent).not.toMatch(/mount|volume|bind/i);
    const button = screen.getByRole('button', { name: 'Erase and set up' });
    expect(button).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    expect(api.requestEraseToken).toHaveBeenCalledWith('S5Y1', 'erase');
  });

  it('does not offer the erase while something stands in the way, and says why', () => {
    const blocked = disk({ release: { arrays: ['md0'], groups: [], groupBytes: 0, blocker: 'The RAID array md0 on this disk also uses the disk sdc, so erasing this disk would break that disk too. Detach sdc, or remove it from the set, first.' } });
    render(<SetupDialog disk={blocked} all={[blocked]} onClose={() => undefined} />);
    expect(screen.getByLabelText(/Format it/)).toBeDisabled();
    expect(screen.getByText(/also uses the disk sdc/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Erase and set up' })).toBeDisabled();
    expect(api.setupDisk).not.toHaveBeenCalled();
  });
});

describe('Disks page', () => {
  it('shows a disk from another system as one Yard can erase and set up, not as impossible', async () => {
    render(<DisksPage />);
    expect(await screen.findByText(/Part of a storage set from another system \(3 RAID arrays, 1 LVM group with 7.3 TB\)\. Yard can erase it and set it up\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Set up disk' })).toBeInTheDocument();
  });
});
