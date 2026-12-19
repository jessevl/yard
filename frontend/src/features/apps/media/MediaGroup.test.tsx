/**
 * @file MediaGroup.test.tsx
 * @description The Media group: installed apps with a state and Open; tick boxes and one line for the others; "Set up N apps"; the sheet's three steps and exact payload; the progress list from the returned jobs.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useJobsStore } from '@/stores/jobsStore';
import { useMediaStore } from '@/stores/mediaStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useCatalogueStore } from '@/stores/prebuiltStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { MediaGroup } from './MediaGroup';
import { job, mediaList } from './mediaFixtures';

vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, className }: { href: string; children: React.ReactNode; className?: string }) => <a href={href} className={className}>{children}</a> }));
const api = vi.hoisted(() => ({
  setupMedia: vi.fn(),
  getIdentity: vi.fn(),
  getJob: vi.fn(),
  listPrebuilt: vi.fn(),
  listDisks: vi.fn(),
  getStorageMap: vi.fn(),
  listAppRoutes: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
  followJobLog: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const route = { id: 'r1', host: 'sabnzbd.orchard.local', app: 'sabnzbd', target: '', home: true, tailnet: false, public: false, problem: '' };

beforeEach(() => {
  vi.clearAllMocks();
  useMediaStore.getState().reset();
  useCatalogueStore.getState().reset();
  useJobsStore.setState({ jobs: {}, actions: {} });
  useStorageMapStore.setState({ map: null, error: null });
  api.getStorageMap.mockImplementation(async () => useStorageMapStore.getState().map ?? { disks: [], summary: { sentence: '', worst: 'covered' } });
  useUpdatesStore.setState({ routes: { sabnzbd: [route] } });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: [] });
  api.getJob.mockResolvedValue(job('x', 'running'));
  api.listPrebuilt.mockResolvedValue([]);
  api.listDisks.mockResolvedValue({ disks: [] });
  api.listAppRoutes.mockResolvedValue({ yardHost: 'orchard.local', routes: [] });
});

const fact = (label: string) => screen.getByText(label).closest('div') as HTMLElement;
const setUpButton = () => screen.getByRole('button', { name: /^Set up \d+ apps?$/ });

describe('MediaGroup', () => {
  it('shows an installed app with its state and Open', () => {
    render(<MediaGroup entries={mediaList(['sabnzbd'])} />);
    const sab = within(screen.getByTestId('prebuilt-row-sabnzbd'));
    expect(sab.getByText('Running')).toBeInTheDocument();
    expect(sab.getByRole('link', { name: 'Open SABnzbd' })).toHaveAttribute('href', 'https://sabnzbd.orchard.local');
    expect(sab.queryByRole('checkbox')).toBeNull();
    expect(sab.getByTestId('media-mark-sabnzbd').querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
  });

  it('shows an app that is not installed with a tick box and a line', () => {
    render(<MediaGroup entries={mediaList()} />);
    const sab = within(screen.getByTestId('prebuilt-row-sabnzbd'));
    expect(sab.getByRole('checkbox', { name: 'Add SABnzbd' })).toBeChecked();
    expect(sab.getByText('SABnzbd does things.')).toBeInTheDocument();
  });

  it('counts the apps and turns the button off when none is ticked', () => {
    render(<MediaGroup entries={mediaList()} />);
    expect(setUpButton()).toHaveAccessibleName('Set up 1 app');
    expect(setUpButton()).toBeEnabled();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Add SABnzbd' }));
    expect(setUpButton()).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Add SABnzbd' }));
    expect(setUpButton()).toHaveAccessibleName('Set up 1 app');
    expect(setUpButton()).toBeEnabled();
  });

  it('walks the three steps and posts the setup, then shows the progress', async () => {
    api.setupMedia.mockResolvedValue({ jobs: [{ app: 'sabnzbd', jobId: 'j2' }] });
    api.getJob.mockImplementation(async (id: string) =>
      job(id, 'running', { message: 'Downloading, 38%' }),
    );
    api.listDisks.mockResolvedValue({ disks: [{ serial: 'S2', name: 'data1', usage: { used: 1_000_000_000_000, size: 4_000_000_000_000 } }] });
    useCatalogueStore.setState({ disks: [{ serial: 'S2', name: 'data1', usage: { used: 1e12, size: 4e12 } } as never] });
    const mapDisk = { bytes: 4e12, free: 3e12, attached: true, mounted: true, parts: [], ifLost: '' };
    const diskMap = { disks: [{ ...mapDisk, serial: 'S1', name: 'system', role: 'system', use: ['apps'] }, { ...mapDisk, serial: 'S2', name: 'data1', role: 'data', use: ['files'] }], summary: { sentence: '', worst: 'covered' } };
    useStorageMapStore.setState({ map: diskMap as never });
    api.getStorageMap.mockResolvedValue(diskMap);
    render(<MediaGroup entries={mediaList()} />);
    fireEvent.click(setUpButton());

    // The three steps are on one sheet; Set up waits for the sign-in.
    expect(await screen.findByRole('heading', { name: 'Set up 1 app' })).toBeInTheDocument();
    const setUp = screen.getByRole('button', { name: 'Set up' });
    expect(setUp).toBeDisabled();
    expect(screen.getByText('media-stack/usenet')).toBeInTheDocument();
    expect(screen.getByText('media-stack/media')).toBeInTheDocument();
    expect(screen.getByText(/Both on data1, so a finished download moves into the library instantly/)).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'App data' })).toHaveTextContent('Yard keeps them under the apps folder on system');
    expect(screen.getByRole('region', { name: 'Files' })).toBeInTheDocument();
    expect(screen.getByText(/data1, 3 TB free: media-stack folder/)).toBeInTheDocument();
    expect(fact('Backed up')).toHaveTextContent('Settings only; not the files');
    fireEvent.change(screen.getByLabelText('User name'), { target: { value: 'jelle' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'short' } });
    expect(setUp).toBeDisabled();
    expect(screen.getByText(/At least 10 characters/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } });
    // Without a home domain the apps are named <id>.local (<id>.<domain> once one is set).
    expect(screen.getByText(/^[a-z]+\.local$/)).toBeInTheDocument();
    expect(setUp).toBeEnabled();
    fireEvent.click(setUp);
    await waitFor(() => expect(api.setupMedia).toHaveBeenCalledTimes(1));
    expect(api.setupMedia).toHaveBeenCalledWith({ apps: ['sabnzbd'], user: 'jelle', password: 'correct horse battery', filesDisk: 'S2' });

    // Progress
    const list = await screen.findByRole('list', { name: 'Setup progress' });
    expect(await within(list).findByText('Downloading, 38%')).toBeInTheDocument();
    expect(within(list).getByText('Downloading, 38%')).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' }).at(-1) as HTMLElement);
    expect(screen.queryByRole('list', { name: 'Setup progress' })).toBeNull();
    expect(useMediaStore.getState().started).toBeNull();
  });

  it('shows a refusal as it is', async () => {
    api.setupMedia.mockRejectedValue(Object.assign(new Error('Pick a Files disk first.'), { status: 400, response: { message: 'Pick a Files disk first.' } }));
    render(<MediaGroup entries={mediaList()} />);
    fireEvent.click(setUpButton());
    fireEvent.change(await screen.findByLabelText('User name'), { target: { value: 'jelle' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: '0123456789' } });
    fireEvent.click(screen.getByRole('button', { name: 'Set up' }));
    expect(await screen.findByText(/Pick a Files disk first|could not start/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Set up' })).toBeEnabled();
  });
});
