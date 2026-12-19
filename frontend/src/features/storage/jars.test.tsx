/**
 * @file jars.test.tsx
 * @description The jars in the Disks screens: the Disks page's hero shows a shelf of jars, one bay per disk, each a button with its name and a status word, and a dashed bay for a disk not set up; Overview's Disks card starts each row with a small jar, for the disk behind the filesystem when the store knows it and from the filesystem's own use when not.
 * Used by: the test run.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, StorageSummary } from '@/api';
import { DisksCard } from '@/features/overview/OverviewCards';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { DisksPage } from './DisksPage';

const api = vi.hoisted(() => ({
  listDisks: vi.fn(),
  refreshDisks: vi.fn(),
  getDisk: vi.fn(),
  listFolders: vi.fn(),
  getUsage: vi.fn(),
  getBackups: vi.fn(),
  getStorageMap: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: React.ReactNode }) => <a href={href} {...rest}>{children}</a> }));

function disk(patch: Partial<Disk> = {}): Disk {
  return {
    id: 'd1', serial: 'S1', name: 'data1', model: 'WD Red', path: '/dev/sdb', kind: 'HDD', size: 8e12, role: 'data', use: [], suggestedUse: [], useHint: '', mount: '/mnt/data1', fs: 'ext4', uuid: '', attached: true, mounted: true, new: false,
    hasData: true, ejected: false, managed: true, usage: { used: 4.9e12, size: 8e12 }, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: true, temperature: 34,
    powerOnHours: 100, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

const list = (disks: Disk[]) => ({ disks, summary: { used: 0, size: 0, disks: disks.length, new: 0 }, smartMissing: false, checkedAt: '' });

beforeEach(() => {
  vi.clearAllMocks();
  api.getStorageMap.mockResolvedValue({ disks: [], summary: { sentence: '' } });
  useStorageMapStore.setState({ map: null, error: null });
  useDisksStore.setState({ list: null, error: null, actionError: null });
});
afterEach(() => {
  globalThis.__media = () => false;
});

describe('Disks page shelf of jars', () => {
  const NEW = disk({ serial: 'N1', name: '', model: 'TOSHIBA HDWG480', new: true, role: '', mounted: false, usage: null });

  it('shows a bay per disk with its name and a status word, a dashed bay for a disk not set up, and none while the disks are read', async () => {
    api.listDisks.mockResolvedValue(list([disk(), disk({ serial: 'S2', name: 'data2', usage: { used: 1e12, size: 4e12 }, health: 'watch' }), disk({ serial: 'S3', name: 'usb', attached: false, usage: null }), NEW]));
    render(<DisksPage />);
    const shelf = await screen.findByTestId('disk-jars');
    expect(within(shelf).getAllByRole('button')).toHaveLength(4);
    expect(within(shelf).getByRole('button', { name: 'data1, Healthy. Show details' })).toBeInTheDocument();
    expect(within(shelf).getByText('Watch')).toBeInTheDocument();
    expect(within(shelf).getByText('Not attached')).toBeInTheDocument();
    expect(within(shelf).getByText('8 TB · not set up')).toBeInTheDocument();
    expect(shelf.querySelectorAll('svg[aria-hidden="true"]')).toHaveLength(4);
  });

  it('puts at most eight bays on the shelf', async () => {
    api.listDisks.mockResolvedValue(list(Array.from({ length: 9 }, (_, i) => disk({ serial: `S${i}`, name: `d${i}` }))));
    render(<DisksPage />);
    expect(within(await screen.findByTestId('disk-jars')).getAllByRole('button')).toHaveLength(8);
  });

  it('a bay opens its disk like the card does, and the dashed bay opens the setup', async () => {
    api.listDisks.mockResolvedValue(list([disk(), NEW]));
    api.getDisk.mockResolvedValue({ ...disk(), smart: null, baseline: null, folders: [], apps: [] });
    render(<DisksPage />);
    const bay = await screen.findByRole('button', { name: /^data1, Healthy/ });
    expect(bay).toHaveAttribute('aria-pressed', 'false');
    fireEvent.click(bay);
    await waitFor(() => expect(screen.getByRole('button', { name: /^data1, Healthy/ })).toHaveAttribute('aria-pressed', 'true'));
    fireEvent.click(screen.getByRole('button', { name: /^Set up the new disk/ }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('shows no shelf while the disks are read', () => {
    api.listDisks.mockReturnValue(new Promise(() => undefined));
    render(<DisksPage />);
    expect(screen.queryByTestId('disk-jars')).toBeNull();
    expect(screen.getByRole('status', { name: 'Reading the disks…' })).toBeInTheDocument();
  });
});

describe('Overview Disks card jars', () => {
  const storage: StorageSummary = {
    filesystems: [
      { mount: '/mnt/data1', device: '/dev/sdb1', fsType: 'ext4', size: 8e12, used: 4.9e12, free: 3.1e12, disk: 'sdb', label: 'data1' },
      { mount: '/mnt/other', device: '/dev/sdz1', fsType: 'ext4', size: 2e12, used: 1e12, free: 1e12, disk: 'sdz', label: 'other' },
    ],
  } as StorageSummary;

  it('starts each row with a small jar, for the known disk or from the filesystem alone, and keeps its words', async () => {
    api.listDisks.mockResolvedValue(list([disk({ health: 'watch' })]));
    useDisksStore.setState({ list: list([disk({ health: 'watch' })]) as never });
    const { container } = render(<DisksCard storage={storage} />);
    const rows = container.querySelectorAll('li');
    expect(rows).toHaveLength(2);
    for (const row of rows) {
      const box = row.querySelector('svg[aria-hidden="true"]');
      expect(box).not.toBeNull();
      expect(box?.getAttribute('width')).toBe('40');
    }
    expect(screen.getByText('data1')).toBeInTheDocument();
    expect(screen.getByText('Watch')).toBeInTheDocument();
    expect(screen.getByText('1 disk needs a look')).toBeInTheDocument();
    expect(container.querySelectorAll('svg[aria-hidden="true"]').length).toBeGreaterThanOrEqual(2);
  });
});
