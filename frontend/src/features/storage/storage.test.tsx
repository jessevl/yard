/**
 * @file storage.test.tsx
 * @description The Storage screens: erasing a disk that holds data needs "erase" typed before the button works and the token is asked for first; a blank disk needs no typed word; mounting as it is sends no confirmation; the Disks page shows the new-disk banner and the Watch chip with the rising count; creating a folder sends exactly what was entered and shows the server's refusal.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Disk, MapDisk } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { useFoldersStore } from '@/stores/foldersStore';
import { DiskPanel } from './DiskPanel';
import { DisksPage } from './DisksPage';
import { FolderDialog } from './FolderDialogs';
import { SetupDialog } from './SetupDialog';

const api = vi.hoisted(() => ({
  listDisks: vi.fn(),
  refreshDisks: vi.fn(),
  getDisk: vi.fn(),
  requestEraseToken: vi.fn(),
  setupDisk: vi.fn(),
  ignoreDisk: vi.fn(),
  listFolders: vi.fn(),
  createFolder: vi.fn(),
  getUsage: vi.fn(),
  getJob: vi.fn(),
  followJobLog: vi.fn(() => () => undefined),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function disk(patch: Partial<Disk> = {}): Disk {
  return {
    id: 'd1', serial: 'S1', name: '', model: 'TOSHIBA N300', path: '/dev/sdc', kind: 'HDD', size: 8e12, role: '', use: [], suggestedUse: [], useHint: '', mount: '', fs: '', uuid: '', attached: true, mounted: false, new: true,
    hasData: false, ejected: false, managed: false, usage: null, partitions: [], lastSeen: null, job: '', health: 'unknown', findings: [], smartSupported: false, temperature: null,
    powerOnHours: 0, wearUsed: -1, testRunning: false, asleep: false, tests: null, ...patch,
  };
}

const withData = disk({
  hasData: true,
  partitions: [{ path: '/dev/sdc1', fs: 'ntfs', label: 'Old', size: 7e12, mountpoints: [], usable: false }],
});

beforeEach(() => {
  vi.clearAllMocks();
  api.requestEraseToken.mockResolvedValue({ token: 'tok', expiresAt: '' });
  api.setupDisk.mockResolvedValue({ jobId: 'j1' });
  api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: false, checkedAt: '' });
  api.getJob.mockResolvedValue({ id: 'j1', kind: 'disk.setup', resource: 'disk:S1', status: 'running', progress: 20, message: 'Creating the partition', actor: '', error: '', created: '', started: '', finished: '' });
  useDisksStore.setState({ list: null, error: null, actionError: null });
  useFoldersStore.setState({ folders: null, usage: null, history: {}, error: null });
});

describe('SetupDialog', () => {
  it('needs "erase" typed before a disk that holds data is erased, then asks for the token and starts the setup', async () => {
    render(<SetupDialog disk={withData} all={[withData]} onClose={() => undefined} />);
    const button = screen.getByRole('button', { name: 'Erase and set up' });
    expect(button).toBeDisabled();
    expect(screen.getByRole('alert')).toHaveTextContent('Everything on this disk will be erased');
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    expect(api.requestEraseToken).toHaveBeenCalledWith('S1', 'erase');
    expect(api.setupDisk).toHaveBeenCalledWith('S1', { mode: 'format', name: 'data1', role: 'data', use: ['apps', 'files'], fs: 'ext4', confirm: 'tok' });
    expect(await screen.findByTestId('job-note')).toBeInTheDocument();
  });

  it('needs no typed word for a blank disk', async () => {
    const blank = disk();
    render(<SetupDialog disk={blank} all={[blank]} onClose={() => undefined} />);
    expect(screen.queryByLabelText('Type erase to confirm')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Format and set up' }));
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    expect(api.requestEraseToken).toHaveBeenCalledWith('S1', '');
  });

  it('mounts what is on the disk without asking for a confirmation', async () => {
    const ext = disk({ hasData: true, partitions: [{ path: '/dev/sdc1', fs: 'ext4', label: 'photos', size: 4e12, mountpoints: [], usable: true }] });
    render(<SetupDialog disk={ext} all={[ext]} onClose={() => undefined} />);
    expect(screen.getByLabelText(/Use what is on it/)).toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'Set up disk' }));
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    expect(api.requestEraseToken).not.toHaveBeenCalled();
    expect(api.setupDisk).toHaveBeenCalledWith('S1', { mode: 'mount', name: 'data1', role: 'data', use: ['apps', 'files'], partition: '/dev/sdc1' });
  });

  it("offers what the disk is for with Yard's suggestion picked and its reason, and sends the uses", async () => {
    const hdd = disk({ suggestedUse: ['files'], useHint: 'Large and slower. Best for media, downloads and backups of files.' });
    render(<SetupDialog disk={hdd} all={[hdd]} onClose={() => undefined} />);
    const used = screen.getByLabelText('Used for');
    expect(used).toHaveValue('files');
    expect(used).toHaveAccessibleDescription(/Large and slower/);
    expect([...used.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['App data and files', 'Files', 'App data', 'Backups']);
    fireEvent.click(screen.getByRole('button', { name: 'Format and set up' }));
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    expect(api.setupDisk).toHaveBeenCalledWith('S1', expect.objectContaining({ role: 'data', use: ['files'] }));
  });

  it('sends a backup disk without uses and names it usb', async () => {
    const usb = disk({ kind: 'USB', suggestedUse: ['backup'] });
    render(<SetupDialog disk={usb} all={[usb]} onClose={() => undefined} />);
    expect(screen.getByLabelText('Used for')).toHaveValue('backup');
    fireEvent.click(screen.getByRole('button', { name: 'Format and set up' }));
    await waitFor(() => expect(api.setupDisk).toHaveBeenCalled());
    const sent = api.setupDisk.mock.calls[0]?.[1];
    expect(sent).toMatchObject({ role: 'backup', name: 'usb1' });
    expect(sent).not.toHaveProperty('use');
  });

  it('refuses a name the server would refuse', () => {
    const blank = disk();
    render(<SetupDialog disk={blank} all={[blank]} onClose={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Bad Name' } });
    expect(screen.getByRole('button', { name: 'Format and set up' })).toBeDisabled();
    expect(screen.getByText(/1 to 12 lower-case letters/)).toBeInTheDocument();
  });
});

describe('DisksPage', () => {
  it('shows the new-disk banner and a disk with a rising count as Watch', async () => {
    const watched = disk({
      id: 'd2', serial: 'S2', name: 'data2', model: 'ST4000VN006', role: 'data', new: false, mounted: true, mount: '/mnt/data2', fs: 'ext4', hasData: true, health: 'watch',
      smartSupported: true, temperature: 37, powerOnHours: 47310, usage: { used: 1.8e12, size: 4e12 },
      findings: [{ kind: 'reallocated', level: 'watch', title: '8 sectors were remapped', advice: 'Check your backups and plan a replacement.' }],
    });
    api.listDisks.mockResolvedValue({ disks: [disk(), watched], summary: { used: 1.8e12, size: 4e12, disks: 1, new: 1 }, smartMissing: false, checkedAt: '' });
    render(<DisksPage />);
    expect(await screen.findByText('New disk found: TOSHIBA N300, 8 TB')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Set up disk' })).toBeInTheDocument();
    const card = await screen.findByTestId('disk-S2');
    expect(within(card).getByText('8 sectors were remapped')).toBeInTheDocument();
    expect(within(card).getByText('1.8 TB used')).toBeInTheDocument();
    expect(screen.getByText('This server')).toBeInTheDocument();
    expect(screen.getByText('App data and files')).toBeInTheDocument();
  });

  it('asks to install smartmontools when it is missing', async () => {
    api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: true, checkedAt: '' });
    render(<DisksPage />);
    expect(await screen.findByText('Disk health needs smartmontools')).toBeInTheDocument();
  });

  it('leaves "Not now" to the server', async () => {
    api.listDisks.mockResolvedValue({ disks: [disk()], summary: { used: 0, size: 0, disks: 0, new: 1 }, smartMissing: false, checkedAt: '' });
    api.ignoreDisk.mockResolvedValue(undefined);
    render(<DisksPage />);
    fireEvent.click(await screen.findByRole('button', { name: 'Not now' }));
    await waitFor(() => expect(api.ignoreDisk).toHaveBeenCalledWith('S1', true));
  });
});

describe('DiskPanel', () => {
  it('marks the rising count and shows the advice', async () => {
    const watched = disk({
      serial: 'S2', name: 'data2', role: 'data', new: false, mounted: true, mount: '/mnt/data2', health: 'watch', smartSupported: true, temperature: 37, powerOnHours: 47310,
      findings: [{ kind: 'reallocated', level: 'watch', title: '8 sectors were remapped', advice: 'Back it up now; replace it if the number grows.' }],
    });
    api.getDisk.mockResolvedValue({
      ...watched,
      smart: { supported: true, passed: true, reallocated: 8, pending: 0, uncorrectable: 0, crc: 0, wearUsed: -1, testRunning: false, testRemaining: 0, tests: [{ type: 'Short offline', result: 'ok', passed: true, lifetimeHours: 47298 }] },
      baseline: { base: { at: '', reallocated: 0, pending: 0, uncorrectable: 0, crc: 0, wearUsed: -1 }, history: [] },
      schedule: { short: { enabled: true, weekday: 0, hour: 3 }, long: { enabled: true, day: 1, hour: 2 }, lastShort: '', lastLong: '' },
      folders: [{ id: 'f1', name: 'Media' }],
      apps: [{ id: 'jellyfin', name: 'Jellyfin' }],
      appsKnown: true,
    });
    const mapDisk: MapDisk = { serial: 'S2', name: 'data2', role: 'data', use: ['files'], bytes: 4e12, free: 2e12, attached: true, mounted: true, ifLost: 'Archive is lost.', parts: [{ kind: 'folder', ref: 'a', label: 'Archive', apps: [], path: '/mnt/data2/a', bytes: 1e12, backup: { state: 'uncovered', jobs: [], last: null } }] };
    await act(async () => {
      render(<DiskPanel disk={watched} mapDisk={mapDisk} onSetup={() => undefined} />);
    });
    expect(await screen.findByText('8, rising')).toBeInTheDocument();
    expect(screen.getByText('Back it up now; replace it if the number grows.')).toBeInTheDocument();
    expect(screen.getByText('Sunday at 03:00')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Run a long test' })).toBeEnabled();
    expect(screen.getByRole('region', { name: 'If this disk failed' })).toHaveTextContent('Lost: no backup');
  });

  it('says a sleeping disk is asleep and shows its last reading', async () => {
    const watched = disk({ serial: 'S2', name: 'data2', role: 'data', new: false, mounted: true, mount: '/mnt/data2', smartSupported: true, temperature: 37, powerOnHours: 47310 });
    api.getDisk.mockResolvedValue({
      ...watched,
      smart: { supported: true, passed: true, asleep: true, reallocated: 8, pending: 0, uncorrectable: 0, crc: 0, wearUsed: -1, testRunning: false, testRemaining: 0, tests: [] },
      baseline: { base: { at: '', reallocated: 0, pending: 0, uncorrectable: 0, crc: 0, wearUsed: -1 }, history: [] },
      schedule: null,
      folders: [],
      apps: [],
      appsKnown: true,
    });
    const mapDisk: MapDisk = { serial: 'S2', name: 'data2', role: 'data', use: ['files'], bytes: 4e12, free: 2e12, attached: true, mounted: true, ifLost: 'Archive is lost.', parts: [{ kind: 'folder', ref: 'a', label: 'Archive', apps: [], path: '/mnt/data2/a', bytes: 1e12, backup: { state: 'uncovered', jobs: [], last: null } }] };
    await act(async () => {
      render(<DiskPanel disk={watched} mapDisk={mapDisk} onSetup={() => undefined} />);
    });
    expect(await screen.findByText(/Asleep: showing the last reading/)).toBeInTheDocument();
  });
});

describe('FolderDialog', () => {
  const data1 = disk({ id: 'disk1', name: 'data1', role: 'data', mount: '/mnt/data1', mounted: true, new: false });

  it('sends the name, disk and path, and shows the server’s refusal', async () => {
    api.createFolder.mockRejectedValueOnce(new ClientResponseError({ status: 409, response: { message: 'A folder is already called "Media".' } }));
    render(<FolderDialog disks={[data1]} onClose={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    fireEvent.change(screen.getByLabelText('Path on the disk'), { target: { value: 'Media' } });
    fireEvent.click(screen.getByRole('button', { name: 'Make folder' }));
    await waitFor(() => expect(api.createFolder).toHaveBeenCalledWith({ name: 'Media', disk: 'disk1', path: 'Media' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('A folder is already called "Media".');
  });
});
