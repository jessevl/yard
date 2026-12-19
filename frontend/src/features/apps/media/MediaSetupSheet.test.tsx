/**
 * @file MediaSetupSheet.test.tsx
 * @description The Where step of the media setup: the disks as radio cards with their uses and space, the backup disk and disks not set up for files disabled with the reason, the disk Yard would pick preselected, the one-disk rule once media apps exist, and `filesDisk` in the request.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MapDisk, StorageMap } from '@/api';
import { useMediaStore } from '@/stores/mediaStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { MediaSetupSheet } from './MediaSetupSheet';
import { mediaList } from './mediaFixtures';

const api = vi.hoisted(() => ({
  setupMedia: vi.fn(),
  getIdentity: vi.fn(),
  getStorageMap: vi.fn(),
  listDisks: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const disk = (serial: string, extra: Partial<MapDisk> = {}): MapDisk => ({
  serial,
  name: serial === 'S1' ? 'system' : serial === 'S2' ? 'data1' : serial.toLowerCase(),
  role: 'data',
  use: ['files'],
  bytes: 4e12,
  free: 3e12,
  attached: true,
  mounted: true,
  parts: [],
  ifLost: '',
  ...extra,
});
const map: StorageMap = {
  disks: [disk('S1', { role: 'system', use: ['apps'] }), disk('S2', { use: ['apps', 'files'] }), disk('S3', { use: ['files'], name: 'data2' }), disk('S4', { role: 'backup', use: [], name: 'backup1' })],
  summary: { sentence: '', worst: 'covered' },
};

beforeEach(() => {
  vi.clearAllMocks();
  useMediaStore.getState().reset();
  useStorageMapStore.setState({ map, error: null });
  api.getStorageMap.mockResolvedValue(map);
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: [] });
  api.listDisks.mockResolvedValue({ disks: [] });
  api.setupMedia.mockResolvedValue({ jobs: [] });
});

const files = () => screen.getByRole('region', { name: 'Files' });

const signIn = () => {
  fireEvent.change(screen.getByLabelText('User name'), { target: { value: 'jelle' } });
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: '0123456789' } });
};
const radio = (name: string) => screen.getByRole('radio', { name });

describe('MediaSetupSheet disk choice', () => {
  it('lists the disks with their uses, preselects the one Yard would pick and disables the rest with the reason', () => {
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={() => undefined} />);
    const group = within(screen.getByRole('radiogroup', { name: 'Disk for downloads and the library' }));
    expect(radio('data1')).toBeChecked();
    expect(radio('data1')).toBeEnabled();
    expect(radio('data2')).toBeEnabled();
    expect(radio('data2')).not.toBeChecked();
    expect(group.getByText('App data')).toBeInTheDocument();
    expect(radio('backup1')).toBeDisabled();
    expect(group.getByText("Only for Yard's backups")).toBeInTheDocument();
    expect(radio('system')).toBeDisabled();
    expect(group.getByText('Not set up for files')).toBeInTheDocument();
    expect(screen.getByText(/Both on data1/)).toBeInTheDocument();
  });

  it('sends the disk that was chosen as filesDisk', async () => {
    const onClose = vi.fn();
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={onClose} />);
    fireEvent.click(radio('data2'));
    expect(screen.getByText(/Both on data2/)).toBeInTheDocument();
    signIn();
    fireEvent.click(screen.getByRole('button', { name: 'Set up' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(api.setupMedia).toHaveBeenCalledWith({ apps: ['sabnzbd'], user: 'jelle', password: '0123456789', filesDisk: 'S3' });
  });

  it('keeps downloads and the library on the disk the media apps already use', async () => {
    const sabnzbd = { placement: { state: { serial: 'S1', name: 'system' }, files: { serial: 'S3', name: 'data2' } } };
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList(['sabnzbd'], { sabnzbd })} onClose={() => undefined} />);
    expect(radio('data2')).toBeChecked();
    expect(radio('data1')).toBeDisabled();
    expect(within(screen.getByRole('radiogroup', { name: 'Disk for downloads and the library' })).getAllByText('Downloads and the library stay on one disk').length).toBe(2);
    signIn();
    fireEvent.click(screen.getByRole('button', { name: 'Set up' }));
    await waitFor(() => expect(api.setupMedia).toHaveBeenCalled());
    expect(api.setupMedia.mock.calls[0]?.[0]).toMatchObject({ filesDisk: 'S3' });
  });

  it('turns Set up off with a word when no disk is set up for files', () => {
    useStorageMapStore.setState({ map: { ...map, disks: [disk('S1', { role: 'system', use: ['apps'] })] } });
    api.getStorageMap.mockResolvedValue({ ...map, disks: [disk('S1', { role: 'system', use: ['apps'] })] });
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={() => undefined} />);
    signIn();
    expect(screen.getByText('No disk is set up for files. Set one up on Disks first.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Set up' })).toBeDisabled();
  });
});

describe('MediaSetupSheet cautions', () => {
  it('shows each disk with its free space of the total', () => {
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={() => undefined} />);
    expect(within(files()).getAllByText(/3 TB free of 4 TB/).length).toBeGreaterThan(0);
  });

  it('warns when the chosen Files disk is small', () => {
    const small: StorageMap = { ...map, disks: map.disks.map((d) => (d.serial === 'S3' ? { ...d, free: 40e9, bytes: 120e9 } : d)) };
    useStorageMapStore.setState({ map: small });
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={() => undefined} />);
    expect(screen.queryByText(/has little room left/)).toBeNull();
    fireEvent.click(radio('data2'));
    expect(screen.getByText(/data2 has little room left/)).toBeInTheDocument();
  });

  it('warns when the Files disk is also the App data disk', () => {
    const entries = mediaList([], { sabnzbd: { placement: { state: { serial: 'S2', name: 'data1' }, files: { serial: 'S2', name: 'data1' } } } });
    render(<MediaSetupSheet apps={['sabnzbd']} entries={entries} onClose={() => undefined} />);
    expect(screen.getByText(/data1 holds both the files and the apps' settings/)).toBeInTheDocument();
    fireEvent.click(radio('data2'));
    expect(screen.queryByText(/holds both the files/)).toBeNull();
  });

  it('summarises both choices before Set up', () => {
    render(<MediaSetupSheet apps={['sabnzbd']} entries={mediaList()} onClose={() => undefined} />);
    expect(screen.getByText(/data1, 3 TB free: media-stack folder/)).toBeInTheDocument();
    expect(screen.getByText(/system: each app's settings/)).toBeInTheDocument();
  });
});
