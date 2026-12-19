/**
 * @file diskMap.test.tsx
 * @description The Disks page with the storage map: the App data and Files switches call the API and the system disk cannot drop Apps, a refusal is shown in the API's words beside the card, the part list shows size and backup state, selecting a part and the part panel say where it is and what a failure loses.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, MapDisk, MapPart, StorageMap } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { DiskCard } from './DiskCard';
import { DisksPage } from './DisksPage';
import { PartPanel } from './PartPanel';

const api = vi.hoisted(() => ({
  listDisks: vi.fn(),
  getStorageMap: vi.fn(),
  setDiskUse: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function disk(patch: Partial<Disk>): Disk {
  return {
    id: 'd', serial: 'S', name: 'data1', model: 'WD Red Plus', path: '/dev/sdb', kind: 'HDD', size: 8e12, role: 'data', use: ['files'], suggestedUse: [], useHint: '', mount: '/mnt/data1', fs: 'ext4', uuid: '',
    attached: true, mounted: true, new: false, hasData: true, ejected: false, managed: true, usage: { used: 3e12, size: 8e12 }, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: false,
    temperature: null, powerOnHours: 0, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

const system = disk({ serial: 'SYS', name: 'system', model: 'Samsung 980', kind: 'NVMe', role: 'system', use: ['apps'], mount: '/' });
const data = disk({});

const mapData: MapDisk = {
  serial: 'S', name: 'data1', role: 'data', use: ['files'], bytes: 8e12, free: 5e12, attached: true, mounted: true,
  ifLost: 'Drift’s files come back from last night’s backup. Harbour’s mail is lost.',
  parts: [
    { kind: 'app', ref: 'drift', label: 'Drift', apps: ['Drift'], path: '/mnt/data1/apps/drift/storage', bytes: 910e9, backup: { state: 'covered', jobs: ['Daily'], last: '2026-11-08T03:00:00Z' } },
    { kind: 'folder', ref: 'mail', label: 'Harbour mail', apps: ['Harbour'], path: '/mnt/data1/mail', bytes: 52e9, backup: { state: 'uncovered', jobs: [], last: null } },
    { kind: 'folder', ref: 'media', label: 'Media', apps: [], path: '/mnt/data1/media', bytes: 3e12, backup: { state: 'skipped', jobs: [], last: null } },
  ],
};
const map: StorageMap = { disks: [mapData], summary: { sentence: 'Harbour’s mail is not backed up.', worst: 'uncovered' } };

beforeEach(() => {
  vi.clearAllMocks();
  api.listDisks.mockResolvedValue({ disks: [system, data], summary: { used: 3e12, size: 8e12, disks: 2, new: 0 }, smartMissing: false, checkedAt: '' });
  api.getStorageMap.mockResolvedValue(map);
  api.setDiskUse.mockResolvedValue(data);
  useDisksStore.setState({ list: null, error: null, actionError: null, useErrors: {}, useNotes: {} });
  useStorageMapStore.setState({ map: null, error: null });
});

describe('Disks with the storage map', () => {
  it('switches App data on for a Files disk through the API, and keeps the last use on', async () => {
    render(<DisksPage />);
    const card = await screen.findByTestId('disk-S');
    fireEvent.click(within(card).getByRole('button', { name: /is for files. Change/ }));
    expect(within(card).getByRole('button', { name: 'Files' })).toBeDisabled();
    fireEvent.click(within(card).getByRole('button', { name: 'App data' }));
    await waitFor(() => expect(api.setDiskUse).toHaveBeenCalledWith('S', ['files', 'apps']));
  });

  it('does not let the system disk drop App data and says why', async () => {
    render(<DisksPage />);
    const card = await screen.findByTestId('disk-SYS');
    fireEvent.click(within(card).getByRole('button', { name: /is for app data. Change/ }));
    const apps = within(card).getByRole('button', { name: 'App data' });
    expect(apps).toBeDisabled();
    expect(apps).toHaveAttribute('title', 'The system disk always keeps app data.');
  });

  it('shows the API’s refusal in plain words beside the card', async () => {
    api.setDiskUse.mockRejectedValueOnce(new ClientResponseError({ status: 409, response: { message: 'Drift keeps files on data1. Move them first.' } }));
    render(<DisksPage />);
    const card = await screen.findByTestId('disk-S');
    fireEvent.click(within(card).getByRole('button', { name: /is for files. Change/ }));
    fireEvent.click(within(card).getByRole('button', { name: 'App data' }));
    expect(await within(card).findByText('Drift keeps files on data1. Move them first.')).toBeInTheDocument();
  });

  it('says plainly that new apps go to the disk only once moved when apps are already installed', async () => {
    const note = 'Apps are already installed, so Yard leaves /srv/yard/apps where it is. New apps go to this disk only once they are moved: open an app and choose Move app data.';
    api.setDiskUse.mockResolvedValueOnce({ ...data, appsBind: 'pending', note });
    render(<DisksPage />);
    const card = await screen.findByTestId('disk-S');
    fireEvent.click(within(card).getByRole('button', { name: /is for files. Change/ }));
    fireEvent.click(within(card).getByRole('button', { name: 'App data' }));
    expect(await within(card).findByTestId('use-note')).toHaveTextContent('New apps go to this disk only once they are moved');
    expect(within(card).getByTestId('use-note')).toHaveTextContent('Move app data');
  });

  it('lists the parts with size and a backup chip with a word, and the free space', async () => {
    render(<DisksPage />);
    const card = await screen.findByTestId('disk-S');
    const rows = await within(card).findAllByRole('listitem');
    expect(rows).toHaveLength(3);
    expect(within(rows[0] as HTMLElement).getByText('Drift')).toBeInTheDocument();
    expect(within(rows[0] as HTMLElement).getByText('Backed up')).toBeInTheDocument();
    expect(within(rows[1] as HTMLElement).getByText('Not backed up')).toBeInTheDocument();
    expect(within(rows[2] as HTMLElement).getByText('Skipped')).toBeInTheDocument();
    expect(within(card).getByText('3 TB used')).toBeInTheDocument();
    expect(within(card).getByLabelText('Folders and shares on data1')).toBeInTheDocument();
  });

  it('opens with the hero: the size of all disks, where new things go and how many places are not backed up', async () => {
    render(<DisksPage />);
    const hero = await screen.findByTestId('server-hero');
    expect(await within(hero).findByText('16 TB on 2 disks')).toBeInTheDocument();
    const where = await within(hero).findByTestId('where-new');
    expect(where).toHaveTextContent('New files go to data1');
    expect(where).toHaveTextContent('1 place not backed up');
    expect(within(where).getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/backups');
  });

  it('selects a part from its row button', () => {
    const onSelectPart = vi.fn();
    render(<DiskCard disk={data} selected={false} onSelect={() => undefined} map={mapData} onSelectPart={onSelectPart} onUse={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: /Harbour mail/ }));
    expect(onSelectPart).toHaveBeenCalledWith('S~folder~mail');
  });

  it('says what is true where a size is missing: Measuring, Not measured yet, Could not measure', () => {
    const none = { bytes: null, backup: { state: 'uncovered' as const, jobs: [], last: null } };
    const unmeasured: MapDisk = {
      ...mapData,
      parts: [
        { kind: 'folder', ref: 'a', label: 'Running', apps: [], path: '/mnt/data1/a', state: 'measuring', ...none },
        { kind: 'folder', ref: 'b', label: 'Waiting', apps: [], path: '/mnt/data1/b', state: 'pending', ...none },
        { kind: 'folder', ref: 'c', label: 'Broken', apps: [], path: '/mnt/data1/c', state: 'failed', error: 'permission denied', ...none },
      ],
    };
    render(<DiskCard disk={data} selected={false} onSelect={() => undefined} map={unmeasured} onSelectPart={() => undefined} onUse={() => undefined} />);
    expect(screen.getByRole('button', { name: /Running/ })).toHaveTextContent('Measuring');
    expect(screen.getByRole('button', { name: /Waiting/ })).toHaveTextContent('Not measured yet');
    const broken = screen.getByRole('button', { name: /Broken/ });
    expect(broken).toHaveTextContent('Could not measure');
    expect(within(broken).getByText('Could not measure')).toHaveAttribute('title', 'Yard could not measure this: permission denied');
  });

  it('says what a backup disk holds and offers Open Backups, with no list of parts', () => {
    const usb = disk({ serial: 'B', name: 'backup-usb', role: 'backup', use: [], kind: 'USB' });
    render(<DiskCard disk={usb} selected={false} onSelect={() => undefined} held={{ snapshots: 31, last: { finishedAt: '2026-11-09T03:10:00Z', changedBytes: 2.1e9 } as never }} />);
    expect(screen.getByText('31 snapshots')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open Backups' })).toHaveAttribute('href', '/backups');
    expect(screen.queryByRole('group')).not.toBeInTheDocument();
  });

  it('groups what is on a disk by kind and puts folders apart from apps’ files', () => {
    render(<DiskCard disk={data} selected={false} onSelect={() => undefined} map={mapData} onSelectPart={() => undefined} onUse={() => undefined} />);
    expect(screen.getByLabelText('Apps’ files on data1')).toHaveTextContent('Drift');
    expect(screen.getByLabelText('Folders and shares on data1')).toHaveTextContent('Harbour mail');
  });
});

describe('PartPanel', () => {
  it('says what it is, its size, last backup, where, and what a failure loses', () => {
    render(<PartPanel part={mapData.parts[0] as MapPart} disk={mapData} />);
    expect(screen.getByText('Drift’s data on data1.')).toBeInTheDocument();
    expect(screen.getByTestId('prop-size')).toHaveTextContent('910 GB');
    expect(screen.getByTestId('prop-last-backup')).toHaveTextContent('Backed up');
    expect(screen.getByText('/mnt/data1/apps/drift/storage')).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'If data1 failed' })).toHaveTextContent('Harbour’s mail is lost.');
  });

  it('names the apps that use a folder', () => {
    render(<PartPanel part={mapData.parts[1] as MapPart} disk={mapData} />);
    expect(screen.getByText('A folder on data1. Used by Harbour.')).toBeInTheDocument();
    expect(screen.getByTestId('prop-last-backup')).toHaveTextContent('Never');
  });
});
